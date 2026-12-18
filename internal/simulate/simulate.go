// Package simulate previews exactly what SaveHub would do, without touching
// anything real. It clones the database (VACUUM INTO) and every save file on
// the devices into a throwaway sandbox, runs the real engine there until it
// settles, and reports every device file it would create, modify or delete,
// the conflicts it would open, and whether any original bytes would be lost.
//
// Unlike DRY_RUN (which judges each file against the current state in
// isolation), a simulation follows the full chain: promotions, fan-out, the
// files that fan-out refuses to overwrite, and the conflicts that follow.
package simulate

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"savehub/internal/adapter"
	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/vault"
)

// FileChange is one difference in a device folder.
type FileChange struct {
	Device string `json:"device"`
	Path   string `json:"path"`
	Change string `json:"change"` // created | modified | deleted
	Before string `json:"before_sha256,omitempty"`
	After  string `json:"after_sha256,omitempty"`
}

// Pass summarizes one engine pass.
type Pass struct {
	Outcomes map[engine.Outcome]int `json:"outcomes"`
	Changes  int                    `json:"device_file_changes"`
}

// ConflictSummary is a conflict the simulation would open.
type ConflictSummary struct {
	Game     string `json:"game"`
	SaveType string `json:"save_type"`
	Core     string `json:"core,omitempty"`
	Slot     int    `json:"slot"`
	Device   string `json:"device"`
	Reason   string `json:"reason"`
	Path     string `json:"path"`
}

// ActiveSummary is the resulting canonical save of one slot.
type ActiveSummary struct {
	Key    string `json:"key"`
	SHA256 string `json:"sha256"`
	Source string `json:"source_device"`
}

// Report is the simulation result.
type Report struct {
	Sandbox       string            `json:"sandbox,omitempty"`
	FilesCloned   int               `json:"files_cloned"`
	Passes        []Pass            `json:"passes"`
	Results       []engine.Result   `json:"first_pass_results"`
	Changes       []FileChange      `json:"device_changes"`
	Conflicts     []ConflictSummary `json:"conflicts"`
	Active        []ActiveSummary   `json:"active_saves"`
	Disabled      map[string]string `json:"disabled_devices,omitempty"`
	Settled       bool              `json:"settled"`
	OriginalFiles int               `json:"original_files_checked"`
	LostFiles     []string          `json:"lost_files"`
	EmptyReplaced []string          `json:"empty_placeholders_replaced"`
}

// Options control a simulation.
type Options struct {
	Keep   bool         // keep the sandbox directory for inspection
	Log    *slog.Logger // engine log (nil = discard)
	TmpDir string       // parent for the sandbox (default os.TempDir)
}

// Run simulates SaveHub against the real configuration in cfg.
func Run(ctx context.Context, cfg config.Config, opt Options) (*Report, error) {
	if opt.Log == nil {
		opt.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if _, err := os.Stat(cfg.DBPath); err != nil {
		return nil, fmt.Errorf("database %s: %w (run `savehub migrate` and register devices first)", cfg.DBPath, err)
	}
	sandbox, err := os.MkdirTemp(opt.TmpDir, "savehub-sim-*")
	if err != nil {
		return nil, err
	}
	if !opt.Keep {
		defer os.RemoveAll(sandbox)
	}
	rep := &Report{Changes: []FileChange{}, Conflicts: []ConflictSummary{}, Active: []ActiveSummary{}, LostFiles: []string{}, EmptyReplaced: []string{}}
	if opt.Keep {
		rep.Sandbox = sandbox
	}

	// 1. Clone the database consistently (works while `serve` is running).
	src, err := db.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	simDB := filepath.Join(sandbox, "config", "savehub.db")
	os.MkdirAll(filepath.Dir(simDB), 0o755)
	_, err = src.DB.ExecContext(ctx, `VACUUM INTO ?`, simDB)
	src.Close()
	if err != nil {
		return nil, fmt.Errorf("clone database: %w", err)
	}
	store, err := db.Open(simDB)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	if _, err := store.Migrate(ctx); err != nil {
		return nil, err
	}

	// 2. Clone every save-like file of every device into the sandbox.
	devs, err := db.ListDevices(ctx, store.DB)
	if err != nil {
		return nil, err
	}
	simDevices := filepath.Join(sandbox, "devices")
	for _, d := range devs {
		ads, err := db.AdaptersForDevice(ctx, store.DB, d.ID)
		if err != nil {
			return nil, err
		}
		n, err := cloneDevice(engine.ResolveRoot(cfg.DevicesDir, d), filepath.Join(simDevices, d.ID), adapter.NewMatcher(ads))
		if err != nil {
			return nil, fmt.Errorf("clone device %s: %w", d.ID, err)
		}
		rep.FilesCloned += n
	}
	// Device roots now live under the sandbox. Keep overlapping devices
	// overlapping so the simulation reports them as disabled, like serve would.
	overlaps := engine.RootOverlaps(cfg.DevicesDir, devs)
	for _, d := range devs {
		root := d.ID
		if _, bad := overlaps[d.ID]; bad {
			root = "_overlap"
		}
		if _, err := store.DB.ExecContext(ctx, `UPDATE devices SET root_path=? WHERE id=?`, root, d.ID); err != nil {
			return nil, err
		}
	}

	// 3. Run the real engine in the sandbox. No Syncthing: every folder is
	// assumed to be fully in sync (the live daemon defers pushes otherwise).
	scfg := cfg
	scfg.DBPath, scfg.DataDir, scfg.DevicesDir = simDB, filepath.Join(sandbox, "data"), simDevices
	scfg.DryRun, scfg.Debounce = false, 0
	e := engine.New(scfg, store, nil, opt.Log)
	e.Vault().Fallback = cfg.HistoryDir()
	if err := e.Reload(ctx); err != nil {
		return nil, err
	}
	rep.Disabled = e.Disabled()

	before, err := snapshot(simDevices)
	if err != nil {
		return nil, err
	}
	prev := before
	for pass := 0; pass < 5; pass++ {
		if err := e.ReconcileAll(ctx); err != nil {
			return nil, err
		}
		e.RescanAll(true)
		results := e.Drain(ctx)
		cur, err := snapshot(simDevices)
		if err != nil {
			return nil, err
		}
		p := Pass{Outcomes: map[engine.Outcome]int{}, Changes: len(diff(prev, cur))}
		for _, r := range results {
			p.Outcomes[r.Outcome]++
		}
		rep.Passes = append(rep.Passes, p)
		if pass == 0 {
			rep.Results = results
		}
		prev = cur
		if pass > 0 && p.Changes == 0 && onlyQuiet(p.Outcomes) {
			rep.Settled = true
			break
		}
	}
	rep.Changes = diff(before, prev)

	// 4. Zero-data-loss check: every original file is either unchanged on the
	// device or its exact bytes exist in history (sandbox or real).
	inHistory := map[string]bool{}
	for _, root := range []string{filepath.Join(scfg.DataDir, "history"), cfg.HistoryDir()} {
		filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
			if err == nil && !de.IsDir() {
				name := de.Name()
				if i := strings.IndexByte(name, '.'); i > 0 {
					name = name[:i]
				}
				inHistory[name] = true
			}
			return nil
		})
	}
	const emptySHA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	for k, sha := range before {
		rep.OriginalFiles++
		if prev[k] == sha || inHistory[sha] {
			continue
		}
		if sha == emptySHA {
			rep.EmptyReplaced = append(rep.EmptyReplaced, k) // zero bytes: nothing to lose
			continue
		}
		rep.LostFiles = append(rep.LostFiles, k)
	}
	sort.Strings(rep.LostFiles)
	sort.Strings(rep.EmptyReplaced)

	// 5. Resulting conflicts and active saves.
	cs, err := db.ListConflicts(ctx, store.DB, db.StatusOpen)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		rep.Conflicts = append(rep.Conflicts, ConflictSummary{Game: c.GameID, SaveType: c.SaveType, Core: c.CoreName, Slot: c.Slot,
			Device: c.DeviceID, Reason: c.Reason, Path: c.IncomingPath})
	}
	sort.Slice(rep.Conflicts, func(i, j int) bool {
		return rep.Conflicts[i].Game+rep.Conflicts[i].Device+rep.Conflicts[i].Path < rep.Conflicts[j].Game+rep.Conflicts[j].Device+rep.Conflicts[j].Path
	})
	act, err := db.ActiveForGame(ctx, store.DB, "")
	if err != nil {
		return nil, err
	}
	for _, a := range act {
		src := ""
		if r, err := db.GetRevision(ctx, store.DB, a.SaveKey, a.ActiveSHA256); err == nil {
			src = r.SourceDeviceID
		}
		rep.Active = append(rep.Active, ActiveSummary{Key: a.SaveKey.String(), SHA256: a.ActiveSHA256, Source: src})
	}
	return rep, nil
}

func onlyQuiet(o map[engine.Outcome]int) bool {
	for k := range o {
		switch k {
		case engine.OutLoopback, engine.OutInSync, engine.OutSnapshotOnly, engine.OutAlreadyDecided,
			engine.OutUnknownGame, engine.OutZeroByte, engine.OutUnmatched, engine.OutIgnored,
			engine.OutDiverged, engine.OutConflictCopy, engine.OutFailedValidation:
			// Conflicts re-detected on a later pass are idempotent (no new rows).
		default:
			return false
		}
	}
	return true
}

// cloneDevice copies every file the device's adapters recognise (plus in-flight
// Syncthing temp files, which affect debounce) preserving mtimes.
func cloneDevice(root, dst string, m *adapter.Matcher) (int, error) {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	n := 0
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if de.IsDir() {
			if rel == ".stfolder" || rel == ".stversions" {
				return filepath.SkipDir
			}
			return nil
		}
		// Save files, in-flight Syncthing temp files, and game.txt sidecars
		// (Pokedaisy names its CRC-keyed state folders with one).
		if _, ok := m.Match(rel); !ok && !adapter.IsIgnored(rel) && de.Name() != "game.txt" {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return err
		}
		os.Chtimes(out, info.ModTime(), info.ModTime())
		n++
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil // device folder not created yet
	}
	return n, err
}

func snapshot(root string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if adapter.IsIgnored(rel) {
			return nil
		}
		sha, _, err := vault.HashFile(p)
		if err != nil {
			return err
		}
		dev, path, _ := strings.Cut(rel, "/")
		out[dev+":"+path] = sha
		return nil
	})
	return out, err
}

func diff(a, b map[string]string) []FileChange {
	var out []FileChange
	for k, sb := range b {
		dev, path, _ := strings.Cut(k, ":")
		if sa, ok := a[k]; !ok {
			out = append(out, FileChange{dev, path, "created", "", sb})
		} else if sa != sb {
			out = append(out, FileChange{dev, path, "modified", sa, sb})
		}
	}
	for k, sa := range a {
		if _, ok := b[k]; !ok {
			dev, path, _ := strings.Cut(k, ":")
			out = append(out, FileChange{dev, path, "deleted", sa, ""})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Device != out[j].Device {
			return out[i].Device < out[j].Device
		}
		return out[i].Path < out[j].Path
	})
	if out == nil {
		out = []FileChange{}
	}
	return out
}

// WriteTable prints a human-readable report.
func WriteTable(w io.Writer, r *Report) {
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "SaveHub simulation: %d file(s) cloned into a sandbox; nothing real was touched.\n", r.FilesCloned)
	if r.Sandbox != "" {
		fmt.Fprintf(tw, "sandbox kept at %s\n", r.Sandbox)
	}
	for d, why := range r.Disabled {
		fmt.Fprintf(tw, "DISABLED %s: %s\n", d, why)
	}
	for i, p := range r.Passes {
		var parts []string
		for k, v := range p.Outcomes {
			parts = append(parts, fmt.Sprintf("%s=%d", k, v))
		}
		sort.Strings(parts)
		fmt.Fprintf(tw, "pass %d: %d device file change(s); %s\n", i+1, p.Changes, strings.Join(parts, " "))
	}
	if r.Settled {
		fmt.Fprintln(tw, "settled: a further pass changed nothing (idempotent)")
	} else {
		fmt.Fprintln(tw, "WARNING: did not settle within 5 passes")
	}

	fmt.Fprintf(tw, "\nPER-FILE DECISIONS (first pass)\nDEVICE\tOUTCOME\tPATH\n")
	for _, x := range r.Results {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", x.Device, x.Outcome, x.Path)
	}
	fmt.Fprintf(tw, "\nDEVICE FILE CHANGES (%d)\nDEVICE\tCHANGE\tPATH\tBEFORE\tAFTER\n", len(r.Changes))
	for _, c := range r.Changes {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.Device, c.Change, c.Path, short(c.Before), short(c.After))
	}
	fmt.Fprintf(tw, "\nCONFLICTS TO REVIEW (%d)\nGAME\tTYPE\tSLOT\tDEVICE\tREASON\tPATH\n", len(r.Conflicts))
	for _, c := range r.Conflicts {
		fmt.Fprintf(tw, "%s\t%s %s\t%d\t%s\t%s\t%s\n", c.Game, c.SaveType, c.Core, c.Slot, c.Device, c.Reason, c.Path)
	}
	fmt.Fprintf(tw, "\nACTIVE SAVES AFTERWARDS (%d)\nKEY\tSOURCE\tSHA\n", len(r.Active))
	for _, a := range r.Active {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", a.Key, a.Source, short(a.SHA256))
	}
	fmt.Fprintf(tw, "\nDATA-LOSS CHECK: %d original file(s) checked; %d lost\n", r.OriginalFiles, len(r.LostFiles))
	for _, l := range r.LostFiles {
		fmt.Fprintf(tw, "LOST %s\n", l)
	}
	for _, l := range r.EmptyReplaced {
		fmt.Fprintf(tw, "replaced empty placeholder (0 bytes) %s\n", l)
	}
	tw.Flush()
}

func short(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}
