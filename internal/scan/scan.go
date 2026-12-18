// Package scan implements the read-only `scan-dry-run` report.
package scan

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"

	"savehub/internal/adapter"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/syncthing"
)

// MatchedFile is a device file mapped onto an adapter.
type MatchedFile struct {
	Device    string `json:"device"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	System    string `json:"system"`
	Core      string `json:"core"`
	Stem      string `json:"stem"`
	Slot      int    `json:"slot"`
	Size      int64  `json:"size"`
	GameID    string `json:"game_id,omitempty"`
	Ambiguous int    `json:"ambiguous_matches,omitempty"`
}

// UnknownStem is a matched save whose stem resolves to no game.
type UnknownStem struct {
	System        string   `json:"system"`
	Stem          string   `json:"stem"`
	Devices       []string `json:"devices"`
	SuggestedGame string   `json:"suggested_alias_for,omitempty"`
}

// Report is the full scan result.
type Report struct {
	DevicesDir        string        `json:"devices_dir"`
	Devices           []string      `json:"devices"`
	UnregisteredDirs  []string      `json:"unregistered_device_dirs,omitempty"`
	DevicesNoAdapters []string      `json:"devices_without_adapters,omitempty"`
	AdapterErrors     []string      `json:"adapter_errors,omitempty"`
	Matched           []MatchedFile `json:"matched"`
	UnknownStems      []UnknownStem `json:"unknown_stems"`
	Unmatched         []string      `json:"unmatched_paths"`
	SyncConflicts     []MatchedFile `json:"sync_conflict_files"`
	ZeroByte          []string      `json:"zero_byte_files"`
	MigrationWarnings []string      `json:"migration_warnings"`
	Syncthing         []FolderCheck `json:"syncthing_folders,omitempty"`
	Games             int           `json:"matched_games"`
}

// FolderCheck is the Syncthing-side readiness of one device folder.
type FolderCheck struct {
	Device   string `json:"device"`
	FolderID string `json:"folder_id"`
	SubPath  string `json:"sub_path"`
	Ready    bool   `json:"ready_for_pushes"`
	Reason   string `json:"reason,omitempty"`
	Path     string `json:"syncthing_path,omitempty"`
	Remotes  int    `json:"remote_devices"`
}

// Run walks every registered device folder read-only. If st is non-nil the
// Syncthing folder of every device is checked as well (read-only API calls).
func Run(ctx context.Context, store *db.Store, devicesDir string, st *syncthing.Client) (*Report, error) {
	r := &Report{DevicesDir: devicesDir, Matched: []MatchedFile{}, UnknownStems: []UnknownStem{}, Unmatched: []string{},
		SyncConflicts: []MatchedFile{}, ZeroByte: []string{}, MigrationWarnings: []string{}}
	devs, err := db.ListDevices(ctx, store.DB)
	if err != nil {
		return nil, err
	}
	games, err := db.ListGames(ctx, store.DB)
	if err != nil {
		return nil, err
	}
	overlaps := engine.RootOverlaps(devicesDir, devs)
	for _, d := range devs {
		if why, bad := overlaps[d.ID]; bad {
			r.MigrationWarnings = append(r.MigrationWarnings, fmt.Sprintf("device %s: %s. SaveHub will not route it; give every device its own Syncthing folder", d.ID, why))
		}
		if len(d.Folders) == 0 {
			r.MigrationWarnings = append(r.MigrationWarnings, fmt.Sprintf("device %s has no Syncthing folder registered; SaveHub will hold back all pushes to it", d.ID))
		}
	}
	if st != nil {
		my, _ := st.MyID(ctx)
		for _, d := range devs {
			for _, df := range d.Folders {
				fc := FolderCheck{Device: d.ID, FolderID: df.FolderID, SubPath: df.SubPath}
				if d.IsShared() {
					fc.Ready, fc.Reason = st.ReadinessShared(ctx, df.FolderID)
				} else {
					fc.Ready, fc.Reason = st.Readiness(ctx, df.FolderID)
				}
				if f, err := st.FolderConfig(ctx, df.FolderID); err == nil {
					fc.Path = f.Path
					for _, x := range f.Devices {
						if x.DeviceID != my {
							fc.Remotes++
						}
					}
					if fc.Remotes > 1 && !d.IsShared() {
						r.MigrationWarnings = append(r.MigrationWarnings, fmt.Sprintf(
							"device %s: Syncthing folder %s is shared with %d remote devices; a SaveHub device folder must be shared with exactly one device (this looks like an old shared saves folder)",
							d.ID, df.FolderID, fc.Remotes))
					}
				}
				r.Syncthing = append(r.Syncthing, fc)
			}
		}
	}
	registeredRoots := map[string]bool{}
	unknown := map[string]*UnknownStem{}
	gameSet := map[string]bool{}

	for _, d := range devs {
		r.Devices = append(r.Devices, d.ID)
		root := engine.ResolveRoot(devicesDir, d)
		registeredRoots[filepath.Clean(root)] = true
		ads, err := db.AdaptersForDevice(ctx, store.DB, d.ID)
		if err != nil {
			return nil, err
		}
		if len(ads) == 0 {
			r.DevicesNoAdapters = append(r.DevicesNoAdapters, d.ID)
		}
		m := adapter.NewMatcher(ads)
		for _, e := range m.Errors {
			r.AdapterErrors = append(r.AdapterErrors, fmt.Sprintf("%s: %v", d.ID, e))
		}
		err = filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
			if err != nil {
				if p == root {
					return err
				}
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if de.IsDir() {
				if rel != "." && adapter.IsIgnored(rel) {
					return filepath.SkipDir
				}
				return nil
			}
			if adapter.IsIgnored(rel) {
				return nil
			}
			info, err := de.Info()
			if err != nil {
				return nil
			}
			all := m.MatchAll(rel)
			if len(all) == 0 {
				r.Unmatched = append(r.Unmatched, d.ID+":"+rel)
				return nil
			}
			res, err := engine.ResolveMatches(ctx, store.DB, all)
			if err != nil {
				return err
			}
			mt := res.Match
			kind := mt.Kind
			if mt.Part != "" {
				kind = "companion:" + mt.Part
			}
			mf := MatchedFile{Device: d.ID, Path: rel, Kind: kind, System: mt.Adapter.SystemID, Core: mt.Adapter.CoreName,
				Stem: mt.Stem, Slot: mt.Slot, Size: info.Size()}
			if len(res.Systems) > 1 && !res.Found {
				mf.System = strings.Join(res.Systems, "|")
			}
			if info.Size() == 0 {
				r.ZeroByte = append(r.ZeroByte, d.ID+":"+rel)
			}
			if res.Ambiguous {
				r.MigrationWarnings = append(r.MigrationWarnings, fmt.Sprintf("device %s: %s matches a registered game in several systems (%s); rename one game or remove an alias",
					d.ID, rel, strings.Join(res.Systems, ", ")))
			} else if res.Found {
				mf.GameID = res.Game.ID
				gameSet[res.Game.ID] = true
			} else if mt.Kind != adapter.KindThumb {
				sys := strings.Join(res.Systems, "|")
				k := sys + "\x00" + mt.Stem
				u := unknown[k]
				if u == nil {
					u = &UnknownStem{System: sys, Stem: mt.Stem}
					for _, s := range res.Systems {
						if g := suggest(games, s, mt.Stem); g != "" {
							u.SuggestedGame = g
							break
						}
					}
					unknown[k] = u
				}
				if !contains(u.Devices, d.ID) {
					u.Devices = append(u.Devices, d.ID)
				}
			}
			if len(d.Folders) > 0 && !insideFolders(d.Folders, rel) {
				r.MigrationWarnings = append(r.MigrationWarnings, fmt.Sprintf("device %s: %s is not inside any registered Syncthing folder (it will be snapshotted, but SaveHub cannot push to it)", d.ID, rel))
			}
			if mt.ConflictCopy {
				r.SyncConflicts = append(r.SyncConflicts, mf)
			} else {
				r.Matched = append(r.Matched, mf)
			}
			return nil
		})
		if err != nil {
			r.AdapterErrors = append(r.AdapterErrors, fmt.Sprintf("%s: walk %s: %v", d.ID, root, err))
		}
	}
	if entries, err := os.ReadDir(devicesDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !registeredRoots[filepath.Clean(filepath.Join(devicesDir, e.Name()))] {
				r.UnregisteredDirs = append(r.UnregisteredDirs, e.Name())
			}
		}
	}
	for _, u := range unknown {
		r.UnknownStems = append(r.UnknownStems, *u)
	}
	sort.Slice(r.UnknownStems, func(i, j int) bool {
		a, b := r.UnknownStems[i], r.UnknownStems[j]
		return a.System+a.Stem < b.System+b.Stem
	})
	r.Games = len(gameSet)
	return r, nil
}

func insideFolders(fs []db.DeviceFolder, rel string) bool {
	for _, f := range fs {
		if f.SubPath == "" || rel == f.SubPath || strings.HasPrefix(rel, f.SubPath+"/") {
			return true
		}
	}
	return false
}

var bracketRe = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)

// NormalizeKey is a deterministic, lossy key used only for alias suggestions:
// lowercase, bracketed tags removed, non-alphanumerics dropped.
func NormalizeKey(s string) string {
	s = bracketRe.ReplaceAllString(strings.ToLower(s), "")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func suggest(games []db.Game, system, stem string) string {
	k := NormalizeKey(stem)
	if k == "" {
		return ""
	}
	found := ""
	for _, g := range games {
		if g.SystemID == system && NormalizeKey(g.CanonicalStem) == k {
			if found != "" {
				return "" // ambiguous: suggest nothing
			}
			found = g.ID
		}
	}
	return found
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// WriteTable prints a human-readable report.
func WriteTable(w io.Writer, r *Report) {
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "SaveHub scan (read-only) of %s\n", r.DevicesDir)
	fmt.Fprintf(tw, "devices: %s\n", strings.Join(r.Devices, ", "))
	for _, s := range r.UnregisteredDirs {
		fmt.Fprintf(tw, "WARN unregistered device dir: %s\n", s)
	}
	for _, s := range r.DevicesNoAdapters {
		fmt.Fprintf(tw, "WARN device without adapters: %s\n", s)
	}
	for _, s := range r.AdapterErrors {
		fmt.Fprintf(tw, "ERROR %s\n", s)
	}
	for _, s := range r.MigrationWarnings {
		fmt.Fprintf(tw, "WARN %s\n", s)
	}
	if len(r.Syncthing) > 0 {
		fmt.Fprintf(tw, "\nSYNCTHING FOLDERS\nDEVICE\tSUB-PATH\tFOLDER\tREMOTES\tREADY\tREASON\n")
		for _, f := range r.Syncthing {
			sub := f.SubPath
			if sub == "" {
				sub = "(root)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%v\t%s\n", f.Device, sub, f.FolderID, f.Remotes, f.Ready, f.Reason)
		}
	}
	fmt.Fprintf(tw, "\nMATCHED (%d files, %d known games)\nDEVICE\tKIND\tSYSTEM\tCORE\tSLOT\tGAME\tPATH\n", len(r.Matched), r.Games)
	for _, m := range r.Matched {
		game := m.GameID
		if game == "" {
			game = "? " + m.Stem
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", m.Device, m.Kind, m.System, m.Core, m.Slot, game, m.Path)
	}
	fmt.Fprintf(tw, "\nUNKNOWN STEMS (%d) - add games or aliases\nSYSTEM\tSTEM\tDEVICES\tSUGGESTED ALIAS FOR\n", len(r.UnknownStems))
	for _, u := range r.UnknownStems {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", u.System, u.Stem, strings.Join(u.Devices, ","), u.SuggestedGame)
	}
	fmt.Fprintf(tw, "\nSYNC-CONFLICT FILES (%d)\n", len(r.SyncConflicts))
	for _, m := range r.SyncConflicts {
		fmt.Fprintf(tw, "%s:%s\n", m.Device, m.Path)
	}
	fmt.Fprintf(tw, "\nZERO-BYTE FILES (%d)\n", len(r.ZeroByte))
	for _, z := range r.ZeroByte {
		fmt.Fprintln(tw, z)
	}
	fmt.Fprintf(tw, "\nUNMATCHED PATHS (%d) - extend adapters if these are saves\n", len(r.Unmatched))
	for _, u := range r.Unmatched {
		fmt.Fprintln(tw, u)
	}
	tw.Flush()
}
