package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"savehub/internal/db"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
)

// EnsureProfileFolders makes sure any app profile configured under a subfolder
// (for example, adding Pokedaisy at base="pokedaisy" on a handheld that only
// has Syncthing saves/ and states/ folders) has a matching Syncthing folder on
// the hub shared with the device, and registers it in device_folders.
//
// In Direct Sync mode (or when Syncthing is not configured or the device is a
// shared group), it is a no-op because the companion app discovers DirectRoots
// directly from profiles.
func EnsureProfileFolders(ctx context.Context, store *db.Store, st *syncthing.Client, devicesDir, deviceID string, ps []profiles.Profile) ([]string, error) {
	if store == nil || st == nil || len(ps) == 0 {
		return nil, nil
	}
	d, err := db.GetDevice(ctx, store.DB, deviceID)
	if err != nil || d.IsShared() {
		return nil, nil
	}
	if db.IsCompanionDirectSync(ctx, store.DB, deviceID) {
		return nil, nil
	}

	// One Syncthing folder per app directory (its saves folder and its states
	// folder), so a device only ever shares exactly what SaveHub needs.
	type want struct {
		sub, label string
	}
	var wants []want
	seenSub := map[string]bool{}
	for _, f := range d.Folders {
		seenSub[strings.Trim(f.SubPath, "/")] = true
	}
	for _, p := range ps {
		if coveredByFolders(d.Folders, p) {
			continue
		}
		layoutName := p.Layout
		if l, ok := profiles.LayoutByID(p.Layout); ok && l.Name != "" {
			layoutName = l.Name
		}
		for _, dir := range ProfileDirs(p) {
			if seenSub[dir.Sub] || coveredPath(d.Folders, dir.Sub) {
				continue
			}
			seenSub[dir.Sub] = true
			wants = append(wants, want{dir.Sub, layoutName + " " + dir.Kind})
		}
	}
	if len(wants) == 0 {
		return nil, nil
	}

	peerID, prefix, prefixFound, err := discoverPeerAndPrefix(ctx, store.DB, st, devicesDir, d)
	if err != nil {
		return nil, err
	}
	if peerID == "" || (!prefixFound && !strings.HasPrefix(d.RootPath, "/")) {
		return nil, nil
	}
	if d.Folders == nil {
		d.Folders = []db.DeviceFolder{}
	}
	devLabel := d.DisplayName
	if devLabel == "" {
		devLabel = d.ID
	}
	var created []string
	changed := false
	for _, w := range wants {
		rel := w.sub
		if r := strings.Trim(d.RootPath, "/"); r != "" {
			rel = path.Join(r, w.sub)
		} else if strings.HasPrefix(d.RootPath, "/") {
			rel = path.Join(strings.TrimRight(d.RootPath, "/"), w.sub)
		}
		hubPath := rel
		if prefix != "" {
			hubPath = strings.TrimRight(prefix, "/") + "/" + rel
		}
		fid := folderID(d.ID, w.sub, w.sub)
		_ = os.MkdirAll(filepath.Join(devicesDir, filepath.FromSlash(rel)), 0o775)
		if _, err := st.FolderConfig(ctx, fid); err != nil {
			if err := st.AddFolder(ctx, syncthing.NewFolder{ID: fid, Label: fmt.Sprintf("SaveHub %s %s", devLabel, w.label), Path: hubPath, DeviceIDs: []string{peerID}}); err != nil {
				return created, fmt.Errorf("create folder %s: %w", fid, err)
			}
			created = append(created, fid)
		}
		d.Folders = append(d.Folders, db.DeviceFolder{FolderID: fid, SubPath: w.sub})
		changed = true
	}

	if changed {
		if err := db.UpsertDevice(ctx, store.DB, d); err != nil {
			return created, fmt.Errorf("register app folder on %s: %w", d.ID, err)
		}
	}
	return created, nil
}

// ProfileDir is one directory an app profile reads and writes.
type ProfileDir struct {
	Sub  string `json:"sub"`  // relative to the device root
	Kind string `json:"kind"` // "saves" | "states" | "files"
}

// ProfileDirs lists an app profile's save and state directories.
func ProfileDirs(p profiles.Profile) []ProfileDir {
	base := strings.Trim(p.Base, "/")
	l, ok := profiles.LayoutByID(p.Layout)
	if !ok {
		if base == "" {
			return nil
		}
		return []ProfileDir{{base, "files"}}
	}
	var out []ProfileDir
	seen := map[string]bool{}
	for i, s := range []string{l.Saves, l.States} {
		s = strings.Trim(s, "/")
		dir := path.Join(base, s)
		if dir == "" || dir == "." || seen[dir] {
			continue
		}
		seen[dir] = true
		kind := "saves"
		if i == 1 {
			kind = "states"
		}
		out = append(out, ProfileDir{dir, kind})
	}
	return out
}

func coveredByFolders(folders []db.DeviceFolder, p profiles.Profile) bool {
	if len(folders) == 0 {
		return false
	}
	base := strings.Trim(p.Base, "/")
	l, ok := profiles.LayoutByID(p.Layout)
	if !ok {
		return coveredPath(folders, base)
	}
	var dirs []string
	for _, s := range []string{l.Saves, l.States} {
		s = strings.Trim(s, "/")
		switch {
		case base != "" && s != "":
			dirs = append(dirs, base+"/"+s)
		case base != "":
			dirs = append(dirs, base)
		case s != "":
			dirs = append(dirs, s)
		}
	}
	if len(dirs) == 0 {
		return coveredPath(folders, base)
	}
	for _, dir := range dirs {
		if !coveredPath(folders, dir) {
			return false
		}
	}
	return true
}

func coveredPath(folders []db.DeviceFolder, rel string) bool {
	rel = strings.Trim(rel, "/")
	for _, f := range folders {
		sub := strings.Trim(f.SubPath, "/")
		if sub == "" || rel == sub || strings.HasPrefix(rel, sub+"/") {
			return true
		}
	}
	return false
}

func discoverPeerAndPrefix(ctx context.Context, q db.DBTX, st *syncthing.Client, devicesDir string, d db.Device) (peerID, prefix string, prefixFound bool, err error) {
	my, err := st.MyID(ctx)
	if err != nil {
		return "", "", false, err
	}
	rootClean := strings.Trim(strings.ReplaceAll(d.RootPath, "\\", "/"), "/")
	for _, f := range d.Folders {
		cfg, cerr := st.FolderConfig(ctx, f.FolderID)
		if cerr != nil {
			continue
		}
		if peerID == "" {
			for _, dev := range cfg.Devices {
				if dev.DeviceID != "" && dev.DeviceID != my {
					peerID = dev.DeviceID
					break
				}
			}
		}
		if !prefixFound {
			cfgPath := strings.TrimRight(strings.ReplaceAll(cfg.Path, "\\", "/"), "/")
			subClean := strings.Trim(strings.ReplaceAll(f.SubPath, "\\", "/"), "/")
			var wantRel string
			switch {
			case rootClean != "" && subClean != "":
				wantRel = rootClean + "/" + subClean
			case rootClean != "":
				wantRel = rootClean
			default:
				wantRel = subClean
			}
			switch {
			case wantRel != "" && strings.HasSuffix(cfgPath, "/"+wantRel):
				prefix = strings.TrimSuffix(cfgPath, "/"+wantRel)
				prefixFound = true
			case wantRel != "" && cfgPath == wantRel:
				prefix = ""
				prefixFound = true
			default:
				if _, pfx, ok := MapFolderPath(devicesDir, cfg.Path); ok {
					prefix = pfx
					prefixFound = true
				}
			}
		}
	}
	if peerID == "" && !d.IsShared() && len(d.Members) == 1 {
		peerID = d.Members[0]
	}
	if !prefixFound {
		if hp := DetectHubPath(ctx, q, st, devicesDir); hp.Found {
			prefix, prefixFound = hp.Prefix, true
		}
	}
	if peerID == "" {
		var sid sql.NullString
		if q.QueryRowContext(ctx, `SELECT syncthing_id FROM companions WHERE device_id=?`, d.ID).Scan(&sid) == nil && sid.String != "" {
			peerID = sid.String
		}
	}
	return peerID, prefix, prefixFound, nil
}

// UncoveredBases lists app directories that no registered Syncthing folder of
// the device covers: applying them makes SaveHub create a new Syncthing
// folder for each (see EnsureProfileFolders).
func UncoveredBases(folders []db.DeviceFolder, ps []profiles.Profile) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range ps {
		if coveredByFolders(folders, p) {
			continue
		}
		for _, dir := range ProfileDirs(p) {
			if seen[dir.Sub] || coveredPath(folders, dir.Sub) {
				continue
			}
			seen[dir.Sub] = true
			out = append(out, dir.Sub)
		}
	}
	return out
}
