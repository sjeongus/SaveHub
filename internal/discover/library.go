package discover

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"savehub/internal/catalog"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/profiles"
)

// registry is every name SaveHub already knows, for quick lookups.
type registry struct {
	stems map[string]bool      // system + stem (canonical names and aliases)
	byKey map[string][]db.Game // system + catalog.GameKey
}

func (r *registry) has(system, stem string) bool {
	return r.stems[system+"\x00"+stem] || r.stems[system+"\x00"+catalog.StripROMExt(stem)]
}

func loadRegistry(ctx context.Context, q db.DBTX) (*registry, error) {
	games, err := db.ListGames(ctx, q)
	if err != nil {
		return nil, err
	}
	r := &registry{stems: map[string]bool{}, byKey: map[string][]db.Game{}}
	byID := map[string]db.Game{}
	add := func(g db.Game, stem string) {
		r.stems[g.SystemID+"\x00"+stem] = true
		k := g.SystemID + "\x00" + catalog.GameKey(stem)
		for _, x := range r.byKey[k] {
			if x.ID == g.ID {
				return
			}
		}
		r.byKey[k] = append(r.byKey[k], g)
	}
	for _, g := range games {
		byID[g.ID] = g
		add(g, g.CanonicalStem)
	}
	rows, err := q.QueryContext(ctx, `SELECT game_id, alias_stem FROM game_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, stem string
		if err := rows.Scan(&id, &stem); err != nil {
			return nil, err
		}
		if g, ok := byID[id]; ok {
			add(g, stem)
		}
	}
	return r, rows.Err()
}

func onDevice(files []fileRef, device string) bool {
	for _, f := range files {
		if f.device == device {
			return true
		}
	}
	return false
}

// SyncedSystems lists the systems a device syncs as a whole ("All games").
func SyncedSystems(ctx context.Context, q db.DBTX, device string) (map[string]bool, error) {
	subs, err := db.ListSubscriptions(ctx, q, device)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, s := range subs {
		if s.GameID == "" && s.Mode == "include" && (s.SyncBattery || s.SyncStates) {
			out[s.SystemID] = true
		}
	}
	return out, nil
}

// Import builds the library from the saves one device has sent: it adjusts the
// device's app folders to what is really there (while SaveHub manages them)
// and registers the games of every system the device syncs. It reports whether
// anything was added, in which case the device should be scanned again.
//
// Only what is certain is registered. A save in a folder several systems share
// waits until its system is chosen, unless the game is known elsewhere.
func Import(ctx context.Context, store *db.Store, devicesDir, device string) (bool, error) {
	changed, err := adjustApps(ctx, store, devicesDir, device)
	if err != nil {
		return changed, err
	}
	rep, err := Run(ctx, store, devicesDir, Options{Apply: true, Device: device})
	if err != nil {
		return changed, err
	}
	return changed || len(rep.Games) > 0, nil
}

func adjustApps(ctx context.Context, store *db.Store, devicesDir, device string) (bool, error) {
	if !db.IsAutoSetup(ctx, store.DB, device) {
		return false, nil
	}
	d, err := db.GetDevice(ctx, store.DB, device)
	if err != nil {
		return false, err
	}
	saved, err := profiles.Load(ctx, store.DB, device)
	if err != nil {
		return false, err
	}
	start, changed := saved, false
	if d.OS == "slot" {
		start, changed = slotProfiles(saved)
	}
	if len(start) == 0 {
		return false, nil // no apps chosen yet: setup offers what it detects
	}
	next, fitted := FitProfiles(start, DetectOne(devicesDir, d).Profiles, engine.ResolveRoot(devicesDir, d))
	if !changed && !fitted {
		return false, nil
	}
	before := systemsOf(saved)
	if err := profiles.Save(ctx, store, device, next); err != nil {
		return false, err
	}
	// Setup turned on the systems its guess covered. Systems that only showed
	// up with the real folders were never offered, so they follow suit.
	on, err := SyncedSystems(ctx, store.DB, device)
	if err != nil || len(on) == 0 {
		return true, err
	}
	states := false
	subs, err := db.ListSubscriptions(ctx, store.DB, device)
	if err != nil {
		return true, err
	}
	for _, s := range subs {
		states = states || (s.Mode == "include" && s.SyncStates)
	}
	for sys := range systemsOf(next) {
		if before[sys] {
			continue
		}
		if err := db.SetSubscription(ctx, store.DB, db.Subscription{DeviceID: device, SystemID: sys, SyncBattery: true, SyncStates: states, Mode: "include"}); err != nil {
			return true, err
		}
	}
	return true, nil
}

// slotProfiles makes sure a slot device has the folders slot uses, ahead of
// any others. slot is the only app on it, so there is nothing to choose.
func slotProfiles(saved []profiles.Profile) ([]profiles.Profile, bool) {
	if len(saved) == 0 {
		return []profiles.Profile{{Layout: "retroarch", Cores: profiles.SlotCores()}}, true
	}
	for i, p := range saved {
		if p.Layout != "retroarch" {
			continue
		}
		have := map[string]bool{}
		for _, c := range p.Cores {
			have[c.Core] = true
		}
		var cores []profiles.Core
		for _, c := range profiles.SlotCores() {
			if !have[c.Core] {
				cores = append(cores, c)
			}
		}
		if len(cores) == 0 {
			return saved, false
		}
		out := append([]profiles.Profile(nil), saved...)
		out[i].Cores = append(cores, p.Cores...)
		return out, true
	}
	return saved, false
}

func systemsOf(ps []profiles.Profile) map[string]bool {
	out := map[string]bool{}
	for _, p := range ps {
		for _, c := range p.Cores {
			for _, s := range c.Systems {
				out[s] = true
			}
		}
	}
	return out
}

// FitProfiles corrects a guessed app configuration with what was detected in
// the device's folder: the core folders in use, their save extension, where
// states live, and whether RetroArch sorts saves into core folders at all.
// Apps themselves are never added or removed.
func FitProfiles(saved, detected []profiles.Profile, root string) ([]profiles.Profile, bool) {
	var out []profiles.Profile
	changed := false
	used := map[string]bool{}
	for _, p := range saved {
		for _, c := range p.Cores {
			used[c.Core] = true
		}
	}
	has := func(layout, base string) bool {
		for _, p := range saved {
			if p.Layout == layout && p.Base == base {
				return true
			}
		}
		return false
	}
	find := func(layout, base string) *profiles.Profile {
		for i := range detected {
			if detected[i].Layout == layout && detected[i].Base == base {
				return &detected[i]
			}
		}
		return nil
	}
	rootID := func(p profiles.Profile) string {
		if p.RootID != "" {
			return p.RootID
		}
		return p.Layout
	}
	for _, p := range saved {
		p.Cores = append([]profiles.Core(nil), p.Cores...)
		l, _ := profiles.LayoutByID(p.Layout)
		if p.Layout != "retroarch-flat" {
			if det := find(p.Layout, p.Base); det != nil && fitCores(&p, *det, l, root, used) {
				changed = true
			}
		}
		if p.Layout != "retroarch" && p.Layout != "retroarch-flat" {
			out = append(out, p)
			continue
		}
		savesDir := filepath.Join(root, filepath.FromSlash(path.Join(p.Base, l.Saves)))
		statesDir := filepath.Join(root, filepath.FromSlash(path.Join(p.Base, l.States)))
		ext, loose := dominantExt(savesDir)
		looseAll := loose + countFiles(statesDir, isStateName)
		sorted := find("retroarch", p.Base)
		switch {
		case p.Layout == "retroarch" && looseAll > 0 && !has("retroarch-flat", p.Base):
			flat := profiles.Profile{Layout: "retroarch-flat", Base: p.Base, Cores: []profiles.Core{profiles.FlatCore(append(p.Cores, profiles.DefaultCores()...), ext)}}
			flat.Cores[0].Files = looseAll
			changed = true
			if sorted == nil {
				flat.RootID = rootID(p)
				out = append(out, flat)
			} else {
				out = append(out, p, flat) // sorting was switched on or off at some point: both are in use
			}
			continue
		case p.Layout == "retroarch-flat" && sorted != nil && !has("retroarch", p.Base):
			np := profiles.Profile{Layout: "retroarch", Base: p.Base, Cores: append([]profiles.Core(nil), sorted.Cores...)}
			inUse := map[string]bool{}
			for _, c := range np.Cores {
				inUse[c.Core] = true
			}
			for _, c := range profiles.DefaultCores() {
				if !inUse[c.Core] {
					np.Cores = append(np.Cores, c)
				}
			}
			changed = true
			if looseAll == 0 {
				np.RootID = rootID(p)
				out = append(out, np)
			} else {
				out = append(out, p, np)
			}
			continue
		case p.Layout == "retroarch-flat" && loose > 0 && len(p.Cores) == 1 && p.Cores[0].Ext != ext:
			p.Cores[0].Ext = ext
			changed = true
		}
		out = append(out, p)
	}
	return out, changed
}

// IsSaveFile reports whether a file name looks like a save or a save state.
func IsSaveFile(n string) bool {
	return !strings.Contains(n, ".sync-conflict-") && (saveExts[strings.ToLower(path.Ext(n))] || isStateName(n))
}

func isStateName(n string) bool {
	return strings.Contains(n, ".state") && !strings.HasSuffix(strings.ToLower(n), ".png")
}

// fitCores merges detected core folders into p and moves the ones in use to
// the front, so games from other devices land where this one plays them.
func fitCores(p *profiles.Profile, det profiles.Profile, l profiles.Layout, root string, used map[string]bool) bool {
	changed := false
	saves := map[string]int{}
	for _, dc := range det.Cores {
		ext, n := dominantExt(filepath.Join(root, filepath.FromSlash(path.Join(p.Base, l.Saves)), dc.Dir))
		saves[dc.Core] = n
		at := -1
		for i := range p.Cores {
			if strings.EqualFold(p.Cores[i].Dir, dc.Dir) || p.Cores[i].Core == dc.Core {
				at = i
			}
		}
		if at < 0 {
			if !used[dc.Core] {
				used[dc.Core] = true
				p.Cores = append(p.Cores, dc)
				changed = true
			}
			continue
		}
		c := &p.Cores[at]
		if (n > 0 && c.Ext != ext) || c.StatesWithSaves != dc.StatesWithSaves || c.Dir != dc.Dir {
			if n > 0 {
				c.Ext = ext
			}
			c.StatesWithSaves, c.Dir = dc.StatesWithSaves, dc.Dir
			changed = true
		}
		if (c.Files == 0) != (dc.Files == 0) {
			c.Files = dc.Files
			changed = true
		}
	}
	if changed {
		// Game Boy cores in use go ahead of mGBA: it can play those games too,
		// but its saves are taken for Game Boy Advance ones.
		rank := func(c profiles.Core) int {
			switch {
			case saves[c.Core] == 0:
				return 2
			case slices.Contains(c.Systems, "gba"):
				return 1
			}
			return 0
		}
		sort.SliceStable(p.Cores, func(i, j int) bool {
			a, b := p.Cores[i], p.Cores[j]
			if ra, rb := rank(a), rank(b); ra != rb {
				return ra < rb
			}
			return saves[a.Core] > saves[b.Core]
		})
	}
	return changed
}
