// Package profiles holds the per-device app configuration ("which apps does
// this device run, where do they keep saves, and which core folders serve
// which systems"). Adapters are generated from it, so the user's choices,
// not guesses, decide where SaveHub reads and writes.
package profiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"savehub/internal/adapter"
	"savehub/internal/catalog"
	"savehub/internal/db"
)

// Layout is a frontend's directory structure, relative to the app's base folder.
type Layout struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Saves       string `json:"saves"`  // saves base
	States      string `json:"states"` // states base
	Flat        bool   `json:"flat"`   // saves sit directly in the saves base (no core folders)
	// Platforms lists the operating systems the app runs on.
	Platforms []string `json:"platforms"`
}

// OSes SaveHub knows about.
var OSes = []struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}{
	{"android", "Android"}, {"steamos", "SteamOS"}, {"linux", "Linux"}, {"windows", "Windows"}, {"macos", "macOS"},
	{"ios", "iOS / iPadOS"}, {"onion", "OnionOS"}, {"muos", "muOS"}, {"slot", "slot"},
}

var desktop = []string{"android", "steamos", "linux", "windows", "macos", "ios"}

// AvailableOn reports whether a layout's app runs on osName ("" = unknown: everything).
func (l Layout) AvailableOn(osName string) bool {
	if osName == "" {
		return true
	}
	for _, p := range l.Platforms {
		if p == osName {
			return true
		}
	}
	return false
}

// GuessOS infers an operating system from a device's name ("" when unsure).
func GuessOS(name string) string {
	n := strings.ToLower(name)
	has := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("onion", "miyoo"):
		return "onion"
	case has("muos", "rg35", "rg40", "rg28", "rgcube", "rg34"):
		return "muos"
	case has("deck", "steamos"):
		return "steamos"
	case has("thor", "odin", "retroid", "rp5", "rp4", "ayn", "pixel", "galaxy", "phone", "android", "shield", "rg556", "rg405", "rg353"):
		return "android"
	case has("iphone", "ipad"):
		return "ios"
	case has("mac"):
		return "macos"
	case has("windows", "desktop", " pc", "pc ", "laptop", "ally", "legion"):
		return "windows"
	}
	return ""
}

// Layouts known to SaveHub.
var Layouts = []Layout{
	{ID: "retroarch", Name: "RetroArch", Description: "Saves and states sorted into one folder per core (RetroArch's “sort by core” on).", Saves: "saves", States: "states", Platforms: append([]string{"slot"}, desktop...)},
	{ID: "retroarch-flat", Name: "RetroArch (unsorted)", Description: "All saves in one folder, all states in another.", Saves: "saves", States: "states", Flat: true, Platforms: desktop},
	{ID: "onion", Name: "OnionOS", Description: "Miyoo Mini / Mini Plus. Base = SD card root.", Saves: "Saves/CurrentProfile/saves", States: "Saves/CurrentProfile/states", Platforms: []string{"onion"}},
	{ID: "muos", Name: "muOS", Description: "Anbernic and others. Base = /mnt/mmc (or the SD card).", Saves: "MUOS/save/file", States: "MUOS/save/state", Platforms: []string{"muos"}},
	{ID: "pokedaisy", Name: "Pokedaisy", Description: "Pokemon-focused GB/GBC/GBA/DS player: one flat saves folder (.sav) and states named by ROM checksum.", Saves: "saves", States: "states", Flat: true, Platforms: []string{"android", "linux", "windows", "macos", "ios"}},
}

// LayoutByID finds a layout.
func LayoutByID(id string) (Layout, bool) {
	for _, l := range Layouts {
		if l.ID == id {
			return l, true
		}
	}
	return Layout{}, false
}

// Core is one core folder of a sorted layout (or the single folder of a flat one).
type Core struct {
	Dir             string   `json:"dir"`               // folder name, e.g. "Gambatte" ("" for flat layouts)
	Core            string   `json:"core"`              // SaveHub core id, e.g. "gambatte"
	Systems         []string `json:"systems"`           // systems whose saves live here
	Ext             string   `json:"ext"`               // battery save extension
	Companions      string   `json:"companions"`        // "rtc={stem}.rtc" relative to the core folder
	StatesWithSaves bool     `json:"states_with_saves"` // this app keeps states next to its saves
	Files           int      `json:"files,omitempty"`   // files seen at detection (ordering hint)
}

// Profile is one app on a device.
type Profile struct {
	ID     int64  `json:"id,omitempty"`
	Layout string `json:"layout"`
	Base   string `json:"base"` // folder inside the device root ("" = the root)
	Cores  []Core `json:"cores"`
	// RootID keeps the folder id the Android app linked when SaveHub changes
	// the layout itself, so the folder doesn't have to be linked again.
	RootID string `json:"root_id,omitempty"`
}

// defaultCores are used for a fresh RetroArch install when nothing shows
// which cores the user prefers.
var defaultCores = []string{"mGBA", "Gambatte", "FCEUmm", "Snes9x", "Mupen64Plus-Next", "SwanStation", "melonDS DS", "Genesis Plus GX", "PicoDrive", "Beetle PCE Fast", "Flycast", "Beetle Saturn"}

// DefaultCores is a sensible RetroArch setup, one core per system or family.
func DefaultCores() []Core {
	var out []Core
	for _, dir := range defaultCores {
		if c, ok := catalog.Lookup(dir); ok {
			out = append(out, Core{Dir: c.Dir, Core: c.ID, Systems: c.Systems, Ext: ".srm", Companions: c.Companions})
		}
	}
	return out
}

// SlotCores is how slot keeps saves: Game Boy Advance the way RetroArch's mGBA
// does, Game Boy and Game Boy Color in folders of its own. Its saves/GBA
// folder is only used when it is set to its own format, so it isn't assumed.
func SlotCores() []Core {
	return []Core{
		{Dir: "mGBA", Core: "mgba", Systems: []string{"gba"}, Ext: ".srm"},
		{Dir: "GB", Core: "dir_gb", Systems: []string{"gb"}, Ext: ".sav"},
		{Dir: "GBC", Core: "dir_gbc", Systems: []string{"gbc"}, Ext: ".sav"},
	}
}

// FlatCore is the single entry of an unsorted RetroArch layout, serving every
// system the given cores serve.
func FlatCore(cores []Core, ext string) Core {
	seen := map[string]bool{}
	c := Core{Core: "retroarch", Systems: []string{}, Ext: ext}
	for _, x := range cores {
		for _, s := range x.Systems {
			if !seen[s] {
				seen[s] = true
				c.Systems = append(c.Systems, s)
			}
		}
	}
	return c
}

// Paths renders a core's save/state templates (for previews and adapters).
func (p Profile) Paths(c Core) (battery, state, thumb string, companions string) {
	l, _ := LayoutByID(p.Layout)
	join := func(parts ...string) string {
		var keep []string
		for _, x := range parts {
			if x != "" {
				keep = append(keep, x)
			}
		}
		return path.Join(keep...)
	}
	saveDir := join(p.Base, l.Saves, c.Dir)
	stateDir := join(p.Base, l.States, c.Dir)
	if c.StatesWithSaves {
		stateDir = saveDir
	}
	battery = join(saveDir, "{stem}{ext}")
	if p.Layout == "pokedaisy" {
		state = join(p.Base, l.States, "{crc32}", "{pdslot}")
		thumb = state + ".png"
	} else {
		state = join(stateDir, "{stem}.state{slot}")
		thumb = state + ".png"
	}
	if c.Companions != "" {
		cs, _ := adapter.ParseCompanions(c.Companions)
		var out []string
		for _, x := range cs {
			out = append(out, x.Name+"="+join(saveDir, x.Template))
		}
		companions = strings.Join(out, "; ")
	}
	return
}

// Adapters generates the adapters for a device's profiles.
func Adapters(deviceID string, ps []Profile) ([]db.Adapter, error) {
	var out []db.Adapter
	seen := map[string]bool{}
	n := 0
	for pi, p := range ps {
		if _, ok := LayoutByID(p.Layout); !ok {
			return nil, fmt.Errorf("unknown layout %q", p.Layout)
		}
		for ci, c := range p.Cores {
			if c.Core == "" {
				return nil, fmt.Errorf("%s: a folder has no core id", p.Layout)
			}
			if len(c.Systems) == 0 {
				return nil, fmt.Errorf("%s/%s: pick at least one system", p.Layout, c.Dir)
			}
			ext := c.Ext
			if ext == "" {
				ext = ".srm"
			}
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			b, s, t, comp := p.Paths(c)
			for _, sys := range c.Systems {
				k := sys + "|" + c.Core
				if seen[k] {
					return nil, fmt.Errorf("core %q serves %s twice on this device; give one of them a different core id", c.Core, sys)
				}
				seen[k] = true
				a := db.Adapter{DeviceID: deviceID, SystemID: sys, CoreName: c.Core, BatteryTemplate: b, StateTemplate: s,
					StateThumbTemplate: t, BatteryExt: ext, Companions: comp, Priority: 1000 - pi*100 - ci}
				for _, tmpl := range []string{a.BatteryTemplate, a.StateTemplate, a.StateThumbTemplate} {
					if _, err := adapter.Compile(tmpl, ext, c.Core); err != nil {
						return nil, err
					}
				}
				if comps, err := adapter.ParseCompanions(comp); err != nil {
					return nil, err
				} else {
					for _, x := range comps {
						if _, err := adapter.Compile(x.Template, ext, c.Core); err != nil {
							return nil, fmt.Errorf("companion %s: %w", x.Name, err)
						}
					}
				}
				out = append(out, a)
				n++
			}
		}
	}
	_ = n
	return out, nil
}

// Load returns a device's profiles in order.
func Load(ctx context.Context, q db.DBTX, deviceID string) ([]Profile, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, config_json FROM device_profiles WHERE device_id=? ORDER BY position, id`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		var id int64
		var js string
		if err := rows.Scan(&id, &js); err != nil {
			return nil, err
		}
		var p Profile
		if err := json.Unmarshal([]byte(js), &p); err != nil {
			return nil, err
		}
		p.ID = id
		out = append(out, p)
	}
	return out, rows.Err()
}

// Save replaces a device's profiles and regenerates their adapters in one
// transaction. Adapters added by hand (no profile) are left alone.
func Save(ctx context.Context, store *db.Store, deviceID string, ps []Profile) error {
	ads, err := Adapters(deviceID, ps)
	if err != nil {
		return err
	}
	return store.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM device_adapters WHERE device_id=? AND profile_id IS NOT NULL`, deviceID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM device_profiles WHERE device_id=?`, deviceID); err != nil {
			return err
		}
		ai := 0
		for pi, p := range ps {
			p.ID = 0
			js, _ := json.Marshal(p)
			res, err := tx.ExecContext(ctx, `INSERT INTO device_profiles(device_id, position, config_json) VALUES(?,?,?)`, deviceID, pi, string(js))
			if err != nil {
				return err
			}
			pid, _ := res.LastInsertId()
			for _, c := range p.Cores {
				for range c.Systems {
					a := ads[ai]
					ai++
					// A hand-made adapter for the same system+core is replaced by the profile's.
					if _, err := tx.ExecContext(ctx, `DELETE FROM device_adapters WHERE device_id=? AND system_id=? AND core_name=?`, deviceID, a.SystemID, a.CoreName); err != nil {
						return err
					}
					id, err := db.UpsertAdapter(ctx, tx, a)
					if err != nil {
						return fmt.Errorf("%s/%s: %w", a.SystemID, a.CoreName, err)
					}
					if _, err := tx.ExecContext(ctx, `UPDATE device_adapters SET profile_id=? WHERE id=?`, pid, id); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

// CatalogCore is a known core folder, offered in the UI.
type CatalogCore struct {
	Dir        string   `json:"dir"`
	Core       string   `json:"core"`
	Systems    []string `json:"systems"`
	Companions string   `json:"companions,omitempty"`
}

// Catalog lists known core folders for pickers.
func Catalog() []CatalogCore {
	var out []CatalogCore
	for _, c := range catalog.Cores {
		if strings.HasPrefix(c.ID, "dir_") {
			continue
		}
		out = append(out, CatalogCore{Dir: c.Dir, Core: c.ID, Systems: c.Systems, Companions: c.Companions})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Dir) < strings.ToLower(out[j].Dir) })
	return out
}
