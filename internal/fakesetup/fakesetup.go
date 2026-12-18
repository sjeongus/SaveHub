// Package fakesetup builds deterministic, realistic fake SaveHub installations
// (device folders + a registered database) for dry runs, simulations and tests.
package fakesetup

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/db"
)

// Base is the fixed reference time all fake mtimes are relative to.
var Base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// Scenario names.
const (
	Migration    = "migration"     // coming from an old Syncthing mesh, all devices subscribed
	ObserveFirst = "observe-first" // same files, devices registered without subscriptions
	SharedFolder = "shared-folder" // an old shared folder mistakenly registered as two devices
)

// Names lists the scenarios.
func Names() []string { return []string{Migration, ObserveFirst, SharedFolder} }

// Description explains a scenario.
func Description(name string) string {
	return map[string]string{
		Migration:    "4 handhelds/PCs that used to share one Syncthing saves folder, now each on its own hub folder; gba/snes/ps1 subscribed",
		ObserveFirst: "the same device contents registered with NO subscriptions (recommended first step of a migration)",
		SharedFolder: "the old shared saves folder registered as two devices (misconfiguration) plus one correctly set-up device",
	}[name]
}

type device struct {
	id, name, root string
	split          bool // saves/ and states/ are separate Syncthing folders
	adapters       []db.Adapter
}

type file struct {
	device, rel string
	data        []byte
	age         time.Duration // mtime = Base - age
}

// Build creates scenario name under dir (dir/config, dir/data, dir/devices).
func Build(ctx context.Context, dir, name string) error {
	var devs []device
	var files []file
	subscribe := true
	switch name {
	case Migration, ObserveFirst:
		devs, files = migrationLayout()
		subscribe = name == Migration
	case SharedFolder:
		devs, files = sharedFolderLayout()
	default:
		return fmt.Errorf("unknown scenario %q (have %v)", name, Names())
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	devicesDir := filepath.Join(dir, "devices")
	for _, f := range files {
		root := f.device
		for _, d := range devs {
			if d.id == f.device {
				root = d.root
			}
		}
		p := filepath.Join(devicesDir, filepath.FromSlash(root), filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.data, 0o644); err != nil {
			return err
		}
		t := Base.Add(-f.age)
		if err := os.Chtimes(p, t, t); err != nil {
			return err
		}
	}
	for _, d := range devs {
		os.MkdirAll(filepath.Join(devicesDir, filepath.FromSlash(d.root), ".stfolder"), 0o755)
	}

	store, err := db.Open(filepath.Join(dir, "config", "savehub.db"))
	if err != nil {
		return err
	}
	defer store.Close()
	if _, err := store.Migrate(ctx); err != nil {
		return err
	}
	q := store.DB
	for _, d := range devs {
		dev := db.Device{ID: d.id, DisplayName: d.name, RootPath: d.root, Folders: []db.DeviceFolder{{FolderID: "fld-" + d.id}}}
		if d.split {
			dev.Folders = []db.DeviceFolder{{FolderID: "fld-" + d.id + "-saves", SubPath: "saves"}, {FolderID: "fld-" + d.id + "-states", SubPath: "states"}}
		}
		if err := db.UpsertDevice(ctx, q, dev); err != nil {
			return err
		}
		for _, a := range d.adapters {
			a.DeviceID = d.id
			if _, err := db.UpsertAdapter(ctx, q, a); err != nil {
				return err
			}
		}
	}
	games := []db.Game{
		{ID: "gba/pokemon_emerald", SystemID: "gba", CanonicalStem: "Pokemon - Emerald Version (USA, Europe)"},
		{ID: "gba/pokemon_unbound", SystemID: "gba", CanonicalStem: "Pokemon Unbound"},
		{ID: "gba/metroid_fusion", SystemID: "gba", CanonicalStem: "Metroid Fusion"},
		{ID: "snes/super_metroid", SystemID: "snes", CanonicalStem: "Super Metroid (Japan, USA) (En,Ja)"},
		{ID: "ps1/final_fantasy_vii", SystemID: "ps1", CanonicalStem: "Final Fantasy VII (USA) (Disc 1)"},
	}
	for _, g := range games {
		if err := db.InsertGame(ctx, q, g); err != nil {
			return err
		}
	}
	db.AddAlias(ctx, q, "gba", "Pokemon Emerald", "gba/pokemon_emerald")
	db.AddAlias(ctx, q, "snes", "Super Metroid", "snes/super_metroid")

	if subscribe {
		subs := []db.Subscription{}
		for _, d := range devs {
			for _, sys := range systemsOf(d) {
				states := sys == "gba"
				subs = append(subs, db.Subscription{DeviceID: d.id, SystemID: sys, SyncBattery: true, SyncStates: states, Mode: "include"})
			}
		}
		for _, s := range subs {
			if err := db.SetSubscription(ctx, q, s); err != nil {
				return err
			}
		}
	}
	return nil
}

func systemsOf(d device) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range d.adapters {
		if !seen[a.SystemID] {
			seen[a.SystemID] = true
			out = append(out, a.SystemID)
		}
	}
	sort.Strings(out)
	return out
}

func preset(p, sys, core, dir, ext string) db.Adapter {
	a, err := adapter.FromPreset(p, "", sys, core, dir, ext)
	if err != nil {
		panic(err)
	}
	return a
}

// sram returns deterministic fake battery-save bytes.
func sram(tag string, size int) []byte {
	b := bytes.Repeat([]byte{0xFF}, size)
	copy(b, []byte("SAVE:"+tag))
	return b
}

func state(tag string) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(bytes.Repeat([]byte("STATE:"+tag+";"), 200))
	zw.Close()
	return buf.Bytes()
}

var png = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}, bytes.Repeat([]byte{7}, 64)...)

func pngTag(tag string) []byte { return append(append([]byte{}, png...), []byte(tag)...) }

func migrationLayout() ([]device, []file) {
	devs := []device{
		{id: "steam_deck", name: "Steam Deck (RetroArch)", root: "steam_deck", split: true, adapters: []db.Adapter{
			preset("retroarch", "gba", "mgba", "mGBA", ".srm"),
			preset("retroarch", "snes", "snes9x", "Snes9x", ".srm"),
			preset("retroarch", "ps1", "swanstation", "SwanStation", ".srm"),
		}},
		{id: "miyoo_mini_plus", name: "Miyoo Mini Plus (OnionOS)", root: "miyoo_mini_plus", adapters: []db.Adapter{
			preset("onion", "gba", "gpsp", "gpSP", ".srm"),
			preset("onion", "snes", "snes9x", "Snes9x", ".srm"),
		}},
		{id: "rg35xxh_muos", name: "RG35XX H (muOS)", root: "rg35xxh_muos", adapters: []db.Adapter{
			preset("muos", "gba", "mgba", "mGBA", ".srm"),
			preset("muos", "ps1", "swanstation", "SwanStation", ".srm"),
		}},
		{id: "android_retroarch", name: "Android phone (RetroArch, unsorted)", root: "android_retroarch", adapters: []db.Adapter{
			preset("retroarch-flat", "gba", "mgba", "", ".srm"),
		}},
	}
	h := time.Hour
	emerald := sram("emerald-hall-of-fame", 128*1024)
	sm := sram("super-metroid-maridia", 8*1024)
	files := []file{
		// Identical everywhere (old mesh was in sync); Miyoo uses a short ROM name (alias).
		{"steam_deck", "saves/mGBA/Pokemon - Emerald Version (USA, Europe).srm", emerald, 72 * h},
		{"miyoo_mini_plus", "Saves/CurrentProfile/saves/gpSP/Pokemon Emerald.srm", emerald, 72 * h},
		{"rg35xxh_muos", "MUOS/save/file/mGBA/Pokemon - Emerald Version (USA, Europe).srm", emerald, 72 * h},
		{"android_retroarch", "saves/Pokemon - Emerald Version (USA, Europe).srm", emerald, 72 * h},

		// Unbound: Deck played most recently; Miyoo has an older, different save;
		// the phone has a zero-byte placeholder (a crashed copy).
		{"steam_deck", "saves/mGBA/Pokemon Unbound.srm", sram("unbound-gym7", 128*1024), 2 * h},
		{"miyoo_mini_plus", "Saves/CurrentProfile/saves/gpSP/Pokemon Unbound.srm", sram("unbound-gym5", 128*1024), 30 * h},
		{"android_retroarch", "saves/Pokemon Unbound.srm", nil, 10 * h},
		// Leftover conflict copy from the old mesh.
		{"miyoo_mini_plus", "Saves/CurrentProfile/saves/gpSP/Pokemon Unbound.sync-conflict-20261115-201500-ABCDEF1.srm", sram("unbound-gym6", 128*1024), 200 * h},

		// Unbound save states: same core (mGBA) on Deck and muOS -> one slot shared;
		// Miyoo's gpSP state is isolated (different core).
		{"steam_deck", "states/mGBA/Pokemon Unbound.state1", state("unbound-deck-slot1"), 3 * h},
		{"steam_deck", "states/mGBA/Pokemon Unbound.state1.png", pngTag("deck-slot1"), 3 * h},
		{"rg35xxh_muos", "MUOS/save/state/mGBA/Pokemon Unbound.state1", state("unbound-muos-slot1"), 50 * h},
		{"rg35xxh_muos", "MUOS/save/state/mGBA/Pokemon Unbound.state1.png", pngTag("muos-slot1"), 50 * h},
		{"miyoo_mini_plus", "Saves/CurrentProfile/states/gpSP/Pokemon Unbound.state1", state("unbound-miyoo-gpsp"), 30 * h},
		{"miyoo_mini_plus", "Saves/CurrentProfile/states/gpSP/Pokemon Unbound.state1.png", pngTag("miyoo-slot1"), 30 * h},
		// Auto-save state on the Deck only.
		{"steam_deck", "states/mGBA/Pokemon Unbound.state.auto", state("unbound-deck-auto"), 2 * h},

		// Metroid Fusion: only the Deck has it; muOS has a corrupt (truncated) state.
		{"steam_deck", "saves/mGBA/Metroid Fusion.srm", sram("fusion-sector3", 64*1024), 5 * h},
		{"rg35xxh_muos", "MUOS/save/state/mGBA/Metroid Fusion.state", state("fusion-muos")[:40], 6 * h},
		// The phone has Fusion under a region-tagged ROM name SaveHub does not know yet.
		{"android_retroarch", "saves/Metroid Fusion (USA).srm", sram("fusion-phone", 64*1024), 400 * h},

		// SNES: identical on Deck and Miyoo (Miyoo uses the alias "Super Metroid").
		{"steam_deck", "saves/Snes9x/Super Metroid (Japan, USA) (En,Ja).srm", sm, 90 * h},
		{"miyoo_mini_plus", "Saves/CurrentProfile/saves/Snes9x/Super Metroid.srm", sm, 90 * h},

		// PS1: muOS has the newest memory card; Deck an older one.
		{"steam_deck", "saves/SwanStation/Final Fantasy VII (USA) (Disc 1).srm", sram("ff7-midgar", 128*1024), 120 * h},
		{"rg35xxh_muos", "MUOS/save/file/SwanStation/Final Fantasy VII (USA) (Disc 1).srm", sram("ff7-junon", 128*1024), 1 * h},

		// A game nobody registered.
		{"steam_deck", "saves/mGBA/Kirby - Nightmare in Dream Land (USA).srm", sram("kirby", 32*1024), 20 * h},

		// Noise: ROMs, a Syncthing transfer in progress, playlists.
		{"steam_deck", "roms/gba/Metroid Fusion.gba", []byte("ROM"), 900 * h},
		{"rg35xxh_muos", "ROMS/GBA/Pokemon Unbound.gba", []byte("ROM"), 900 * h},
		{"rg35xxh_muos", "MUOS/save/file/mGBA/.syncthing.Pokemon Emerald.srm.tmp", []byte("partial"), 0},
		{"android_retroarch", "playlists/Nintendo - Game Boy Advance.lpl", []byte("{}"), 900 * h},
	}
	return devs, files
}

func sharedFolderLayout() ([]device, []file) {
	gba := preset("retroarch", "gba", "mgba", "mGBA", ".srm")
	devs := []device{
		// Both point at the old mesh folder: an unsafe configuration.
		{id: "deck_old_folder", name: "Deck via old shared folder", root: "shared_saves", adapters: []db.Adapter{gba}},
		{id: "phone_old_folder", name: "Phone via old shared folder", root: "shared_saves", adapters: []db.Adapter{gba}},
		// Correct: its own folder.
		{id: "laptop", name: "Laptop (RetroArch)", root: "laptop", adapters: []db.Adapter{gba}},
	}
	files := []file{
		{"deck_old_folder", "saves/mGBA/Pokemon Unbound.srm", sram("unbound-shared", 128*1024), 3 * time.Hour},
		{"laptop", "saves/mGBA/Metroid Fusion.srm", sram("fusion-laptop", 64*1024), 2 * time.Hour},
	}
	return devs, files
}
