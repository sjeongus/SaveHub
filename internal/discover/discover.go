// Package discover detects how each registered device lays out its saves and
// proposes (or, with Apply, registers) adapters and games, so that SaveHub
// can be organised by system without manual per-core configuration.
//
// It is read-only towards device folders: it only lists directories. With
// Apply it writes adapters, games and aliases to the database; never files.
package discover

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"

	"savehub/internal/adapter"
	"savehub/internal/catalog"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/profiles"
)

// layout is a known frontend directory structure.
type layout struct {
	name, saves, states string
}

var layouts = []layout{
	{"retroarch", "saves", "states"},
	{"onion", "Saves/CurrentProfile/saves", "Saves/CurrentProfile/states"},
	{"muos", "MUOS/save/file", "MUOS/save/state"},
}

// Folder is one detected core folder on a device.
type Folder struct {
	Path     string   `json:"path"`
	Core     string   `json:"core"`
	Systems  []string `json:"systems"`
	Ext      string   `json:"battery_ext"`
	Saves    int      `json:"files"`
	Adapters []int64  `json:"adapter_ids,omitempty"`
}

// Device is the detected layout of one device.
type Device struct {
	Device  string   `json:"device"`
	Layout  string   `json:"layout"`
	Folders []Folder `json:"folders"`
	Unknown []string `json:"unknown_folders,omitempty"` // save-like files in folders the catalog does not know
	Systems []string `json:"systems"`
	// Profiles is the detected app configuration (a suggestion until saved).
	Profiles []profiles.Profile `json:"profiles"`
	// Kept is true when the device already had a saved configuration, which
	// discovery never overwrites.
	Kept bool `json:"kept_existing_configuration,omitempty"`
}

// Game is a game discovery would register.
type Game struct {
	System    string   `json:"system"`
	Canonical string   `json:"canonical_stem"`
	Aliases   []string `json:"aliases,omitempty"`
	Devices   []string `json:"devices"`
	Existing  string   `json:"existing_game_id,omitempty"` // already registered; only aliases are added
}

// NeedsSystem is a save in a folder shared by several systems whose game is
// not registered yet: the user must say which system it belongs to.
type NeedsSystem struct {
	Stem    string   `json:"stem"`
	Systems []string `json:"candidate_systems"`
	Paths   []string `json:"paths"`
	core    string
	files   []fileRef
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Report is the discovery result.
type Report struct {
	Devices     []Device      `json:"devices"`
	Games       []Game        `json:"games"`
	NeedsSystem []NeedsSystem `json:"needs_system"`
	Applied     bool          `json:"applied"`
	Subscribed  bool          `json:"subscribed"`
}

// Options control discovery.
type Options struct {
	Apply     bool              // register adapters, games and aliases
	Subscribe bool              // with Apply: subscribe each device to its detected systems (battery + states)
	Assume    map[string]string // core id -> system for unregistered games in shared folders (e.g. gambatte=gbc)
	Overwrite bool              // replace app configurations the user already saved
	// Device limits the run to games found on this device in systems it syncs,
	// read through the apps it is configured with. Its configuration is left alone.
	Device string
}

// fileRef is one save found on a device.
type fileRef struct {
	device, dir, stem string
}

var saveExts = map[string]bool{".srm": true, ".sav": true, ".mcr": true, ".dsv": true, ".eep": true, ".fla": true, ".sra": true, ".mpk": true}
var extraCardRe = regexp.MustCompile(`\.[0-9]\.mcr$`)

// Run detects every device's layout.
func Run(ctx context.Context, store *db.Store, devicesDir string, opt Options) (*Report, error) {
	devs, err := db.ListDevices(ctx, store.DB)
	if err != nil {
		return nil, err
	}
	rep := &Report{Devices: []Device{}, Games: []Game{}, NeedsSystem: []NeedsSystem{}, Applied: opt.Apply, Subscribed: opt.Apply && opt.Subscribe}
	var proposed []db.Adapter
	for _, d := range devs {
		root := engine.ResolveRoot(devicesDir, d)
		dl, ads := detectDevice(d.ID, root, appRoots(d))
		if opt.Device != "" {
			saved, err := db.AdaptersForDevice(ctx, store.DB, d.ID)
			if err != nil {
				return nil, err
			}
			if len(saved) > 0 {
				ads = saved
			}
		}
		rep.Devices = append(rep.Devices, dl)
		proposed = append(proposed, ads...)
	}

	reg, err := loadRegistry(ctx, store.DB)
	if err != nil {
		return nil, err
	}

	// Games: group unregistered stems across devices by system + catalog.GameKey.
	type group struct {
		system, key string
		files       []fileRef
	}
	// Names seen side by side in one folder. "Zelda (USA)" next to "Zelda
	// (Europe)" are two games someone plays, not one game under two names.
	together := map[string]map[string]bool{}
	groups := map[string]*group{}
	needs := map[string]*NeedsSystem{}
	byDevice := map[string][]db.Adapter{}
	for _, a := range proposed {
		byDevice[a.DeviceID] = append(byDevice[a.DeviceID], a)
	}
	for _, d := range devs {
		m := adapter.NewMatcher(byDevice[d.ID])
		root := engine.ResolveRoot(devicesDir, d)
		filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			all := m.MatchAll(rel)
			if len(all) == 0 || all[0].ConflictCopy || all[0].Kind == adapter.KindThumb {
				return nil
			}
			if fi, err := de.Info(); err != nil || fi.Size() == 0 {
				return nil
			}
			stem := all[0].Stem
			coreID := all[0].Adapter.CoreName
			var systems []string
			seen := map[string]bool{}
			known := false
			for _, mt := range all {
				if !seen[mt.Adapter.SystemID] {
					seen[mt.Adapter.SystemID] = true
					systems = append(systems, mt.Adapter.SystemID)
					known = known || reg.has(mt.Adapter.SystemID, stem)
				}
			}
			key := catalog.GameKey(stem)
			if key == "" {
				return nil
			}
			f := fileRef{device: d.ID, dir: path.Dir(rel), stem: stem}
			tk := f.device + "\x00" + f.dir + "\x00" + key
			if together[tk] == nil {
				together[tk] = map[string]bool{}
			}
			together[tk][catalog.StripROMExt(stem)] = true
			if known {
				return nil
			}
			if len(systems) == 1 {
				k := systems[0] + "\x00" + key
				g := groups[k]
				if g == nil {
					g = &group{system: systems[0], key: key}
					groups[k] = g
				}
				g.files = append(g.files, f)
				return nil
			}
			nk := strings.Join(systems, ",") + "\x00" + key
			n := needs[nk]
			if n == nil {
				n = &NeedsSystem{Stem: stem, Systems: systems, core: coreID}
				needs[nk] = n
			}
			n.Paths = append(n.Paths, d.ID+":"+rel)
			n.files = append(n.files, f)
			return nil
		})
	}
	// A shared-folder save whose game key exists in exactly one candidate
	// system (from a single-system folder elsewhere, or the registry) is not
	// ambiguous: it joins that game.
	// Resolve in passes (deterministic order) so that a save resolved by one
	// rule (e.g. mGBA's primary system) can then anchor the same game found in
	// another shared folder (e.g. Pokedaisy's flat folder).
	var pending []string
	for nk := range needs {
		pending = append(pending, nk)
	}
	sort.Strings(pending)
	addTo := func(sys, key string, n *NeedsSystem) {
		k := sys + "\x00" + key
		g := groups[k]
		if g == nil {
			g = &group{system: sys, key: key}
			groups[k] = g
		}
		g.files = append(g.files, n.files...)
	}
	for useDefaults := false; ; {
		progress := false
		var still []string
		for _, nk := range pending {
			n := needs[nk]
			key := nk[strings.IndexByte(nk, 0)+1:]
			var hit []string
			for _, s := range n.Systems {
				if _, ok := groups[s+"\x00"+key]; ok {
					hit = append(hit, s)
				} else if len(reg.byKey[s+"\x00"+key]) > 0 {
					hit = append(hit, s)
				}
			}
			if len(hit) == 0 && useDefaults {
				// No evidence anywhere: use an explicit --assume for this core,
				// else the core's primary system (mGBA -> gba), else ask.
				if s := opt.Assume[n.core]; s != "" && contains(n.Systems, s) {
					hit = []string{s}
				} else if c, ok := catalog.LookupID(n.core); ok && c.Primary != "" {
					hit = []string{c.Primary}
				}
			}
			if len(hit) == 1 {
				addTo(hit[0], key, n)
				progress = true
				continue
			}
			still = append(still, nk)
		}
		pending = still
		if !progress {
			if useDefaults {
				break
			}
			useDefaults = true
		}
	}
	for _, nk := range pending {
		if opt.Device != "" && !onDevice(needs[nk].files, opt.Device) {
			continue
		}
		rep.NeedsSystem = append(rep.NeedsSystem, *needs[nk])
	}
	sort.Slice(rep.NeedsSystem, func(i, j int) bool { return rep.NeedsSystem[i].Stem < rep.NeedsSystem[j].Stem })

	var synced map[string]bool
	if opt.Device != "" {
		if synced, err = SyncedSystems(ctx, store.DB, opt.Device); err != nil {
			return nil, err
		}
	}
	for k, g := range groups {
		if opt.Device != "" && (!synced[g.system] || !onDevice(g.files, opt.Device)) {
			continue
		}
		split := false
		count := map[string]int{}
		devices := map[string]map[string]bool{}
		for _, f := range g.files {
			split = split || len(together[f.device+"\x00"+f.dir+"\x00"+g.key]) > 1
			count[f.stem]++
			if devices[f.stem] == nil {
				devices[f.stem] = map[string]bool{}
			}
			devices[f.stem][f.device] = true
		}
		var stems []string
		for s := range count {
			stems = append(stems, s)
		}
		// Canonical: most common stem, then the one without a ROM extension,
		// then alphabetical. Deterministic.
		sort.Slice(stems, func(i, j int) bool {
			a, b := stems[i], stems[j]
			if count[a] != count[b] {
				return count[a] > count[b]
			}
			ar, br := catalog.StripROMExt(a) != a, catalog.StripROMExt(b) != b
			if ar != br {
				return !ar
			}
			return a < b
		})
		devsOf := func(stems ...string) []string {
			out := []string{}
			for _, s := range stems {
				for d := range devices[s] {
					out = appendUnique(out, d)
				}
			}
			sort.Strings(out)
			return out
		}
		existing := reg.byKey[k]
		if split || len(existing) > 1 {
			// No telling which one a name belongs to: every name is its own game.
			names := map[string][]string{}
			var order []string
			for _, s := range stems {
				n := catalog.StripROMExt(s)
				if names[n] == nil {
					order = append(order, n)
				}
				names[n] = append(names[n], s)
			}
			for _, n := range order {
				rep.Games = append(rep.Games, Game{System: g.system, Canonical: n, Devices: devsOf(names[n]...)})
			}
			continue
		}
		game := Game{System: g.system, Canonical: catalog.StripROMExt(stems[0]), Devices: devsOf(stems...)}
		if len(existing) == 1 {
			game.Existing = existing[0].ID
			game.Canonical = existing[0].CanonicalStem
		}
		for _, s := range stems {
			if n := catalog.StripROMExt(s); n != game.Canonical {
				game.Aliases = appendUnique(game.Aliases, n)
			}
		}
		rep.Games = append(rep.Games, game)
	}
	sort.Slice(rep.Games, func(i, j int) bool {
		if rep.Games[i].System != rep.Games[j].System {
			return rep.Games[i].System < rep.Games[j].System
		}
		return rep.Games[i].Canonical < rep.Games[j].Canonical
	})

	if !opt.Apply {
		return rep, nil
	}
	// Apps: save the detected configuration only for devices that have none
	// yet; a configuration the user has chosen is never replaced.
	for i, d := range rep.Devices {
		if opt.Device != "" {
			break
		}
		existing, err := profiles.Load(ctx, store.DB, d.Device)
		if err != nil {
			return rep, err
		}
		if len(existing) > 0 && !opt.Overwrite {
			rep.Devices[i].Kept = true
			continue
		}
		if len(d.Profiles) == 0 {
			continue
		}
		if err := profiles.Save(ctx, store, d.Device, d.Profiles); err != nil {
			return rep, fmt.Errorf("%s: %w", d.Device, err)
		}
	}
	err = store.InTx(ctx, func(tx *sql.Tx) error { return apply(ctx, tx, rep, opt) })
	return rep, err
}

func apply(ctx context.Context, tx db.DBTX, rep *Report, opt Options) error {
	for _, g := range rep.Games {
		gid := g.Existing
		if gid == "" {
			var err error
			if gid, err = engine.NewGameID(ctx, tx, g.System, g.Canonical); err != nil {
				return err
			}
			if err := db.InsertGame(ctx, tx, db.Game{ID: gid, SystemID: g.System, CanonicalStem: g.Canonical}); err != nil {
				return fmt.Errorf("game %s: %w", g.Canonical, err)
			}
		}
		for _, al := range g.Aliases {
			if err := db.AddAlias(ctx, tx, g.System, al, gid); err != nil {
				return err
			}
		}
	}
	if opt.Subscribe {
		for _, d := range rep.Devices {
			for _, s := range d.Systems {
				if err := db.SetSubscription(ctx, tx, db.Subscription{DeviceID: d.Device, SystemID: s, SyncBattery: true, SyncStates: true, Mode: "include"}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// DetectOne returns the detected (suggested) app configuration of one device.
func DetectOne(devicesDir string, d db.Device) Device {
	dl, _ := detectDevice(d.ID, engine.ResolveRoot(devicesDir, d), appRoots(d))
	return dl
}

// appRoots lists where apps may live inside a device folder: the device root
// plus the parent of every registered Syncthing folder sub-path (a device with
// folders "retroarch/saves" and "pokedaisy/saves" has apps at "retroarch" and
// "pokedaisy"). Lets one device carry several frontends ("app profiles").
func appRoots(d db.Device) []string {
	seen := map[string]bool{"": true}
	out := []string{""}
	for _, f := range d.Folders {
		if f.SubPath == "" {
			continue
		}
		for _, cand := range []string{path.Dir(f.SubPath), f.SubPath} {
			if cand == "." {
				cand = ""
			}
			if !seen[cand] {
				seen[cand] = true
				out = append(out, cand)
			}
		}
	}
	return out
}

// detectDevice inspects one device folder (and the app roots inside it).
func detectDevice(deviceID, root string, apps []string) (Device, []db.Adapter) {
	dl := Device{Device: deviceID, Folders: []Folder{}, Systems: []string{}, Profiles: []profiles.Profile{}}
	sysSet := map[string]bool{}
	usedCore := map[string]bool{}
	addLayout := func(name string) {
		if dl.Layout == "" {
			dl.Layout = name
		} else if !strings.Contains("+"+dl.Layout+"+", "+"+name+"+") {
			dl.Layout += "+" + name
		}
	}
	for _, app := range apps {
		join := func(rel string) string {
			if app == "" {
				return rel
			}
			return path.Join(app, rel)
		}
		if isPokedaisy(root, app) {
			addLayout(join("pokedaisy"))
			saveDir := filepath.Join(root, filepath.FromSlash(join("saves")))
			ext, nsave := dominantExt(saveDir)
			if nsave == 0 {
				ext = ".sav"
			}
			nstate := countStateDirs(filepath.Join(root, filepath.FromSlash(join("states"))))
			c := catalog.Pokedaisy
			dl.Folders = append(dl.Folders, Folder{Path: join("saves"), Core: c.ID, Systems: c.Systems, Ext: ext, Saves: nsave + nstate})
			for _, s := range c.Systems {
				sysSet[s] = true
			}
			if !usedCore[c.ID] {
				usedCore[c.ID] = true
				dl.Profiles = append(dl.Profiles, profiles.Profile{Layout: "pokedaisy", Base: app,
					Cores: []profiles.Core{{Core: c.ID, Systems: c.Systems, Ext: ext, Files: nsave + nstate}}})
			}
			continue // a Pokedaisy folder is not also read as a RetroArch one
		}
		for _, l0 := range layouts {
			l := layout{l0.name, join(l0.saves), join(l0.states)}
			var saveDirs, stateDirs []string
			if existsExact(root, l.saves) {
				saveDirs = listDirs(filepath.Join(root, filepath.FromSlash(l.saves)))
			}
			if existsExact(root, l.states) {
				stateDirs = listDirs(filepath.Join(root, filepath.FromSlash(l.states)))
			}
			if len(saveDirs) == 0 && len(stateDirs) == 0 {
				continue
			}
			addLayout(join(l.name))
			prof := profiles.Profile{Layout: l0.name, Base: app}
			for _, base := range []string{l.saves, l.states} {
				if n := countFiles(filepath.Join(root, filepath.FromSlash(base)), func(n string) bool {
					return saveExts[strings.ToLower(path.Ext(n))] || (strings.Contains(n, ".state") && !strings.HasSuffix(strings.ToLower(n), ".png"))
				}); n > 0 {
					dl.Unknown = append(dl.Unknown, fmt.Sprintf("%s/ (%d file(s) not in a core folder; system unknown)", base, n))
				}
			}
			names := map[string]bool{}
			for _, n := range append(saveDirs, stateDirs...) {
				names[n] = true
			}
			var sorted []string
			for n := range names {
				sorted = append(sorted, n)
			}
			sort.Strings(sorted)
			for _, dir := range sorted {
				saveDir := filepath.Join(root, filepath.FromSlash(l.saves), dir)
				stateDir := filepath.Join(root, filepath.FromSlash(l.states), dir)
				ext, nsave := dominantExt(saveDir)
				isState := func(n string) bool {
					return strings.Contains(n, ".state") && !strings.HasSuffix(strings.ToLower(n), ".png")
				}
				nstate := countFiles(stateDir, isState)
				stateBase := l.states
				if inSaves := countFiles(saveDir, isState); nstate == 0 && inSaves > 0 {
					stateBase, nstate = l.saves, inSaves // this frontend keeps states next to its saves
				}
				if dir == "pokedaisy-backups" {
					continue // Pokedaisy's own dated backups; never synced
				}
				core, ok := catalog.Lookup(dir)
				if !ok {
					if nsave > 0 || nstate > 0 {
						dl.Unknown = append(dl.Unknown, path.Join(l.saves, dir))
					}
					continue
				}
				if nsave == 0 && nstate == 0 {
					continue
				}
				f := Folder{Path: path.Join(l.saves, dir), Core: core.ID, Systems: core.Systems, Ext: ext, Saves: nsave + nstate}
				dl.Folders = append(dl.Folders, f)
				for _, s := range core.Systems {
					sysSet[s] = true
				}
				if usedCore[core.ID] {
					continue // same core already configured from another app folder
				}
				usedCore[core.ID] = true
				prof.Cores = append(prof.Cores, profiles.Core{Dir: dir, Core: core.ID, Systems: core.Systems, Ext: ext,
					Companions: core.Companions, StatesWithSaves: stateBase == l.saves, Files: nsave + nstate})
			}
			if len(prof.Cores) > 0 {
				// Most-used folders first: they become the default for new games.
				sort.SliceStable(prof.Cores, func(i, j int) bool { return prof.Cores[i].Files > prof.Cores[j].Files })
				dl.Profiles = append(dl.Profiles, prof)
			}
		}
	}
	ads, _ := profiles.Adapters(deviceID, dl.Profiles)
	for s := range sysSet {
		dl.Systems = append(dl.Systems, s)
	}
	sort.Strings(dl.Systems)
	if dl.Layout == "" {
		dl.Layout = "unknown"
	}
	return dl, ads
}

var _ = adapter.ParseCompanions

// existsExact reports whether rel exists under root with exactly this case
// for every path segment (device layouts are case-sensitive on Linux even
// when the hub's filesystem is not).
func existsExact(root, rel string) bool {
	cur := root
	for _, seg := range strings.Split(rel, "/") {
		ents, err := os.ReadDir(cur)
		if err != nil {
			return false
		}
		found := false
		for _, e := range ents {
			if e.IsDir() && e.Name() == seg {
				found = true
				break
			}
		}
		if !found {
			return false
		}
		cur = filepath.Join(cur, seg)
	}
	return true
}

var crcDirRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}$`)

// isPokedaisy recognises a Pokedaisy data folder: saves/ holding save files
// directly (no core subfolders other than pokedaisy-backups) plus either a
// pokedaisy-backups folder or a states/ folder of ROM-CRC32 subfolders.
func isPokedaisy(root, app string) bool {
	j := func(rel string) string {
		if app == "" {
			return rel
		}
		return path.Join(app, rel)
	}
	if !existsExact(root, j("saves")) {
		return false
	}
	saves := filepath.Join(root, filepath.FromSlash(j("saves")))
	for _, d := range listDirs(saves) {
		if d != "pokedaisy-backups" {
			return false
		}
	}
	if existsExact(root, j("saves/pokedaisy-backups")) {
		return true
	}
	return existsExact(root, j("states")) && countStateDirs(filepath.Join(root, filepath.FromSlash(j("states")))) > 0
}

func countStateDirs(p string) int {
	n := 0
	for _, d := range listDirs(p) {
		if crcDirRe.MatchString(d) {
			n++
		}
	}
	return n
}

func listDirs(p string) []string {
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

func countFiles(dir string, ok func(string) bool) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if !e.IsDir() && ok(e.Name()) && !strings.Contains(e.Name(), ".sync-conflict-") {
			n++
		}
	}
	return n
}

// dominantExt returns the most common battery-save extension in dir.
func dominantExt(dir string) (string, int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ".srm", 0
	}
	counts := map[string]int{}
	total := 0
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || strings.Contains(n, ".sync-conflict-") || extraCardRe.MatchString(strings.ToLower(n)) {
			continue
		}
		ext := strings.ToLower(path.Ext(n))
		if saveExts[ext] {
			counts[path.Ext(n)]++
			total++
		}
	}
	best, bestN := ".srm", 0
	for e, c := range counts {
		if c > bestN || (c == bestN && e < best) {
			best, bestN = e, c
		}
	}
	return best, total
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// WriteTable prints a human-readable report.
func WriteTable(w io.Writer, r *Report) {
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	if r.Applied {
		fmt.Fprintln(tw, "SaveHub discovery: APPLIED (adapters, games and aliases written to the database; no device files touched)")
	} else {
		fmt.Fprintln(tw, "SaveHub discovery: preview only (run with --apply to register)")
	}
	for _, d := range r.Devices {
		fmt.Fprintf(tw, "\nDEVICE %s  layout=%s  systems=%s\nFOLDER\tCORE\tSYSTEMS\tEXT\tFILES\n", d.Device, d.Layout, strings.Join(d.Systems, ","))
		for _, f := range d.Folders {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\n", f.Path, f.Core, strings.Join(f.Systems, ","), f.Ext, f.Saves)
		}
		for _, u := range d.Unknown {
			fmt.Fprintf(tw, "%s\t(unknown core folder: add it in Setup)\t\t\t\n", u)
		}
	}
	nNew, nAlias := 0, 0
	for _, g := range r.Games {
		if g.Existing == "" {
			nNew++
		}
		nAlias += len(g.Aliases)
	}
	fmt.Fprintf(tw, "\nGAMES (%d new, %d aliases)\nSYSTEM\tGAME\tALSO NAMED\tDEVICES\n", nNew, nAlias)
	for _, g := range r.Games {
		name := g.Canonical
		if g.Existing != "" {
			name += " (existing)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", g.System, name, strings.Join(g.Aliases, " | "), strings.Join(g.Devices, ","))
	}
	fmt.Fprintf(tw, "\nNEEDS A SYSTEM (%d): folder serves several systems and the name is not known anywhere else\nNAME\tCANDIDATES\tWHERE\n", len(r.NeedsSystem))
	for _, n := range r.NeedsSystem {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", n.Stem, strings.Join(n.Systems, "|"), strings.Join(n.Paths, ", "))
	}
	tw.Flush()
}
