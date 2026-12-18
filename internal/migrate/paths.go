package migrate

import (
	"os"
	"path/filepath"
	"strings"
)

// MapFolderPath finds where a Syncthing folder (path as Syncthing sees it,
// e.g. "~/retroarch/saves" or "/volume1/syncthing/retroarch/saves") is
// visible inside DEVICES_DIR. It tries the longest suffix of the Syncthing
// path that exists under devicesDir with exactly this case and holds the
// folder marker ".stfolder" that Syncthing creates in every folder root.
//
// It returns the path relative to devicesDir (slash separated) and the
// Syncthing-side prefix that corresponds to devicesDir itself, so new folders
// can be placed consistently ("<prefix>/<rel>" on the Syncthing side).
func MapFolderPath(devicesDir, stPath string) (rel, stPrefix string, ok bool) {
	clean := strings.TrimRight(strings.ReplaceAll(stPath, "\\", "/"), "/")
	segs := strings.Split(clean, "/")
	for i := 0; i < len(segs); i++ {
		suffix := segs[i:]
		if len(suffix) == 0 || (len(suffix) == 1 && suffix[0] == "") {
			continue
		}
		if suffix[0] == "" || suffix[0] == "~" {
			continue
		}
		candidate := strings.Join(suffix, "/")
		if !existsExactDir(devicesDir, candidate) {
			continue
		}
		if _, err := os.Stat(filepath.Join(devicesDir, filepath.FromSlash(candidate), ".stfolder")); err != nil {
			continue
		}
		prefix := strings.Join(segs[:i], "/")
		return candidate, prefix, true
	}
	return "", "", false
}

func existsExactDir(root, rel string) bool {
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
