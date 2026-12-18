package migrate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"savehub/internal/db"
	"savehub/internal/syncthing"
)

// HubPath says where SaveHub's DEVICES_DIR is as the hub's Syncthing sees it,
// so SaveHub can create Syncthing folders that land in DEVICES_DIR.
type HubPath struct {
	Prefix   string `json:"prefix"`    // Syncthing-side path of DEVICES_DIR
	Found    bool   `json:"found"`     // detected (or configured)
	Source   string `json:"source"`    // env | folders | probe
	RootBase string `json:"root_base"` // where new device roots go, relative to DEVICES_DIR ("savehub" or "")
}

var (
	hubPathMu       sync.Mutex
	hubPathCache    *HubPath
	hubPathOverride string
)

// SetHubPathOverride sets SYNCTHING_DEVICES_PATH (skips detection).
func SetHubPathOverride(p string) {
	hubPathMu.Lock()
	hubPathOverride, hubPathCache = strings.TrimRight(p, "/"), nil
	hubPathMu.Unlock()
}

// ForgetHubPath drops the cached detection (e.g. after Syncthing config changes).
func ForgetHubPath() {
	hubPathMu.Lock()
	hubPathCache = nil
	hubPathMu.Unlock()
}

// DetectHubPath finds the Syncthing-side path of DEVICES_DIR: from the env
// override, from any existing Syncthing folder visible in DEVICES_DIR, or by
// creating a short-lived probe directory and looking for it with Syncthing's
// directory browser.
func DetectHubPath(ctx context.Context, q db.DBTX, st *syncthing.Client, devicesDir string) HubPath {
	hubPathMu.Lock()
	defer hubPathMu.Unlock()
	if hubPathCache != nil {
		return *hubPathCache
	}
	hp := HubPath{RootBase: rootBase(devicesDir)}
	switch {
	case hubPathOverride != "":
		hp.Prefix, hp.Found, hp.Source = hubPathOverride, true, "env"
	case st == nil:
		return hp
	default:
		if fs, err := st.Folders(ctx); err == nil {
			for _, f := range fs {
				if _, pfx, ok := MapFolderPath(devicesDir, f.Path); ok {
					hp.Prefix, hp.Found, hp.Source = pfx, true, "folders"
					break
				}
			}
		}
		if !hp.Found {
			if pfx, ok := probeHubPath(ctx, st, devicesDir); ok {
				hp.Prefix, hp.Found, hp.Source = pfx, true, "probe"
			}
		}
	}
	if hp.Found {
		c := hp
		hubPathCache = &c
	}
	return hp
}

// rootBase keeps new devices next to existing SaveHub device folders.
func rootBase(devicesDir string) string {
	if st, err := os.Stat(filepath.Join(devicesDir, "savehub")); err == nil && st.IsDir() {
		return "savehub"
	}
	return ""
}

// NewDeviceRoot is the DEVICES_DIR-relative root for a new device.
func (h HubPath) NewDeviceRoot(id string) string {
	if h.RootBase == "" {
		return id
	}
	return path.Join(h.RootBase, id)
}

// SyncthingPath maps a DEVICES_DIR-relative path to the hub Syncthing's view.
func (h HubPath) SyncthingPath(rel string) string {
	if h.Prefix == "" {
		return rel
	}
	return strings.TrimRight(h.Prefix, "/") + "/" + strings.TrimLeft(rel, "/")
}

// ProbeHubPath looks for devicesDir from Syncthing's side, trying extra
// candidate paths (e.g. one the user typed) before the usual ones.
func ProbeHubPath(ctx context.Context, st *syncthing.Client, devicesDir string, extra ...string) (string, bool) {
	return probeHubPath(ctx, st, devicesDir, extra...)
}

func probeHubPath(ctx context.Context, st *syncthing.Client, devicesDir string, extra ...string) (string, bool) {
	b := make([]byte, 6)
	rand.Read(b)
	name := ".savehub-probe-" + hex.EncodeToString(b)
	// Probe DEVICES_DIR itself and each top-level directory (they may be
	// separate mounts that Syncthing sees at different places).
	subs := []string{""}
	if ents, err := os.ReadDir(devicesDir); err == nil {
		for _, e := range ents {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				subs = append(subs, e.Name())
			}
		}
	}
	var made []string
	defer func() {
		for _, m := range made {
			os.Remove(m)
		}
	}()
	for _, s := range subs {
		p := filepath.Join(devicesDir, filepath.FromSlash(s), name)
		if os.Mkdir(p, 0o755) == nil {
			made = append(made, p)
		}
	}
	candidates := append(extra, "/devices", "/config", "/var/syncthing", "/var/syncthing/devices", "/var/syncthing/Sync", "/data", "/sync", "/syncthing", "/srv/syncthing", "~")
	for _, c := range candidates {
		for _, s := range subs {
			want := path.Join(c, s, name)
			got, err := st.Browse(ctx, want)
			if err != nil {
				continue
			}
			for _, g := range got {
				if strings.TrimRight(filepath.ToSlash(g), "/") == want || strings.HasSuffix(strings.TrimRight(filepath.ToSlash(g), "/"), "/"+path.Join(s, name)) {
					full := strings.TrimRight(filepath.ToSlash(g), "/")
					return strings.TrimSuffix(strings.TrimSuffix(full, "/"+name), "/"+s), true
				}
			}
		}
	}
	return "", false
}
