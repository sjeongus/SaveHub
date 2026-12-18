// Package migrate moves an existing Syncthing save setup under SaveHub:
//
//   - Adopt: register existing (possibly shared) save folders in place.
//     Read-only towards Syncthing and device folders; nothing changes for any
//     device. SaveHub starts versioning and curating immediately.
//   - Split: move one member of a shared folder group onto its own folders,
//     after a preview and explicit confirmation. This is the only part of
//     SaveHub that writes Syncthing configuration (creates folders, and removes
//     a member from the old shared folder once its new folders are in sync).
//     Files are never deleted.
package migrate

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"savehub/internal/db"
	"savehub/internal/discover"
	"savehub/internal/engine"
	"savehub/internal/syncthing"
)

// FolderInfo is one Syncthing folder as seen by adoption.
type FolderInfo struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	SyncthingAt string   `json:"syncthing_path"`
	Rel         string   `json:"devices_dir_path,omitempty"` // where SaveHub sees it under DEVICES_DIR
	Members     []string `json:"members"`                    // remote device names
	MemberIDs   []string `json:"member_ids"`
	Saves       int      `json:"save_files"`
	States      int      `json:"state_files"`
	Status      string   `json:"status"` // adopt | already_registered | not_visible | no_saves
}

// Group is a set of folders adopted as one SaveHub device.
type Group struct {
	DeviceID    string            `json:"device_id"`
	DisplayName string            `json:"display_name"`
	Root        string            `json:"root"`
	Folders     []db.DeviceFolder `json:"folders"`
	MemberIDs   []string          `json:"member_ids"`
	MemberNames []string          `json:"members"`
	Shared      bool              `json:"shared"`
}

// AdoptReport is the result of Adopt.
type AdoptReport struct {
	Folders   []FolderInfo      `json:"folders"`
	Groups    []Group           `json:"groups"`
	Discovery *discover.Report  `json:"discovery,omitempty"`
	Applied   bool              `json:"applied"`
	Notes     []string          `json:"notes"`
	Assume    map[string]string `json:"-"`
}

// Adopt finds save folders in Syncthing and registers them in place.
func Adopt(ctx context.Context, store *db.Store, st *syncthing.Client, devicesDir string, apply bool, assume map[string]string) (*AdoptReport, error) {
	rep := &AdoptReport{Folders: []FolderInfo{}, Groups: []Group{}, Notes: []string{}, Applied: apply}
	folders, err := st.Folders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list syncthing folders: %w", err)
	}
	my, err := st.MyID(ctx)
	if err != nil {
		return nil, err
	}
	devs, err := st.Devices(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range devs {
		names[d.DeviceID] = d.Name
	}
	registered := map[string]bool{}
	existing, err := db.ListDevices(ctx, store.DB)
	if err != nil {
		return nil, err
	}
	for _, d := range existing {
		for _, f := range d.Folders {
			registered[f.FolderID] = true
		}
	}

	var adoptable []FolderInfo
	for _, f := range folders {
		cfg, err := st.FolderConfig(ctx, f.ID)
		if err != nil {
			return nil, err
		}
		fi := FolderInfo{ID: f.ID, Label: f.Label, SyncthingAt: f.Path, Members: []string{}, MemberIDs: []string{}}
		for _, d := range cfg.Devices {
			if d.DeviceID == my {
				continue
			}
			fi.MemberIDs = append(fi.MemberIDs, d.DeviceID)
			n := names[d.DeviceID]
			if n == "" {
				n = d.DeviceID[:7]
			}
			fi.Members = append(fi.Members, n)
		}
		sort.Strings(fi.MemberIDs)
		rel, _, ok := MapFolderPath(devicesDir, f.Path)
		switch {
		case registered[f.ID]:
			fi.Status = "already_registered"
		case !ok:
			fi.Status = "not_visible"
		default:
			fi.Rel = rel
			fi.Saves, fi.States = countSaveFiles(filepath.Join(devicesDir, filepath.FromSlash(rel)))
			if fi.Saves+fi.States == 0 {
				fi.Status = "no_saves"
			} else {
				fi.Status = "adopt"
				adoptable = append(adoptable, fi)
			}
		}
		rep.Folders = append(rep.Folders, fi)
	}
	for _, f := range rep.Folders {
		if f.Status == "not_visible" {
			rep.Notes = append(rep.Notes, fmt.Sprintf("folder %q (%s) is not visible under DEVICES_DIR; mount the directory that contains it to include it", f.Label, f.SyncthingAt))
		}
	}

	// Group folders that sit side by side and are shared with the same devices
	// (e.g. retroarch/saves + retroarch/states) into one SaveHub device.
	byKey := map[string]*Group{}
	var order []string
	for _, f := range adoptable {
		parent := path.Dir(f.Rel)
		root, sub := parent, path.Base(f.Rel)
		if parent == "." || parent == "" {
			root, sub = f.Rel, ""
		}
		key := root + "|" + strings.Join(f.MemberIDs, ",")
		g := byKey[key]
		if g == nil {
			g = &Group{Root: root, MemberIDs: f.MemberIDs, MemberNames: f.Members, Shared: len(f.MemberIDs) > 1}
			byKey[key] = g
			order = append(order, key)
		}
		g.Folders = append(g.Folders, db.DeviceFolder{FolderID: f.ID, SubPath: sub})
	}
	taken := map[string]bool{}
	for _, d := range existing {
		taken[d.ID] = true
	}
	for _, key := range order {
		g := byKey[key]
		base := engine.Slug(path.Base(g.Root))
		if g.Shared {
			base = "shared_" + base
		} else if len(g.MemberNames) == 1 {
			base = engine.Slug(g.MemberNames[0])
		}
		id := base
		for i := 2; taken[id]; i++ {
			id = fmt.Sprintf("%s_%d", base, i)
		}
		taken[id] = true
		g.DeviceID = id
		if g.Shared {
			g.DisplayName = fmt.Sprintf("Shared %s (%d devices)", path.Base(g.Root), len(g.MemberIDs))
		} else if len(g.MemberNames) == 1 {
			g.DisplayName = g.MemberNames[0]
		} else {
			g.DisplayName = path.Base(g.Root)
		}
		rep.Groups = append(rep.Groups, *g)
	}

	if !apply {
		return rep, nil
	}
	for _, g := range rep.Groups {
		d := db.Device{ID: g.DeviceID, DisplayName: g.DisplayName, RootPath: g.Root, Folders: g.Folders}
		if g.Shared {
			d.Kind, d.Members = "shared", g.MemberIDs
		}
		if err := db.UpsertDevice(ctx, store.DB, d); err != nil {
			return rep, fmt.Errorf("register %s: %w", g.DeviceID, err)
		}
	}
	disc, err := discover.Run(ctx, store, devicesDir, discover.Options{Apply: true, Assume: assume})
	if err != nil {
		return rep, err
	}
	rep.Discovery = disc
	// Adopted folders keep working exactly as before: subscribe each to every
	// system detected in it (battery + states).
	for _, g := range rep.Groups {
		for _, dl := range disc.Devices {
			if dl.Device != g.DeviceID {
				continue
			}
			for _, s := range dl.Systems {
				if err := db.SetSubscription(ctx, store.DB, db.Subscription{DeviceID: g.DeviceID, SystemID: s, SyncBattery: true, SyncStates: true, Mode: "include"}); err != nil {
					return rep, err
				}
			}
		}
	}
	return rep, nil
}

// countSaveFiles counts save-like and state files (up to three levels deep).
func countSaveFiles(dir string) (saves, states int) {
	base := strings.Count(filepath.Clean(dir), string(filepath.Separator))
	filepath.WalkDir(dir, func(p string, de os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if de.IsDir() {
			if strings.Count(filepath.Clean(p), string(filepath.Separator))-base > 3 || strings.HasPrefix(de.Name(), ".st") {
				return filepath.SkipDir
			}
			return nil
		}
		n := strings.ToLower(de.Name())
		switch {
		case strings.Contains(n, ".state") && !strings.HasSuffix(n, ".png"):
			states++
		case strings.HasSuffix(n, ".srm"), strings.HasSuffix(n, ".sav"), strings.HasSuffix(n, ".mcr"), strings.HasSuffix(n, ".dsv"):
			saves++
		}
		return nil
	})
	return
}

// WriteAdoptTable prints an adoption report.
func WriteAdoptTable(w io.Writer, r *AdoptReport) {
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	if r.Applied {
		fmt.Fprintln(tw, "SaveHub adopt: APPLIED (registered in SaveHub; Syncthing and all devices unchanged)")
	} else {
		fmt.Fprintln(tw, "SaveHub adopt: preview only (run with --apply; this never changes Syncthing or any device)")
	}
	fmt.Fprintf(tw, "\nSYNCTHING FOLDERS\nFOLDER\tLABEL\tSTATUS\tSAVES\tSTATES\tMEMBERS\tSYNCTHING PATH\n")
	for _, f := range r.Folders {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\t%s\n", f.ID, f.Label, f.Status, f.Saves, f.States, strings.Join(f.Members, ", "), f.SyncthingAt)
	}
	fmt.Fprintf(tw, "\nSAVEHUB DEVICES\nDEVICE\tKIND\tROOT\tFOLDERS\tMEMBERS\n")
	for _, g := range r.Groups {
		var fs []string
		for _, f := range g.Folders {
			sub := f.SubPath
			if sub == "" {
				sub = "(root)"
			}
			fs = append(fs, sub+"="+f.FolderID)
		}
		kind := "device"
		if g.Shared {
			kind = "shared"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", g.DeviceID, kind, g.Root, strings.Join(fs, ", "), strings.Join(g.MemberNames, ", "))
	}
	for _, n := range r.Notes {
		fmt.Fprintf(tw, "NOTE %s\n", n)
	}
	tw.Flush()
	if r.Discovery != nil {
		fmt.Fprintln(w)
		discover.WriteTable(w, r.Discovery)
	}
}
