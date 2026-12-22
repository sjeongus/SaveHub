package vault

import (
	"os"
	"path/filepath"
	"sort"

	"savehub/internal/adapter"
)

// ConflictCopiesOf lists the sync-conflict copies beside abs whose content has
// the given hash, oldest first.
func ConflictCopiesOf(abs, sha string) []string {
	entries, err := os.ReadDir(filepath.Dir(abs))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		orig, ok := adapter.StripSyncConflict(e.Name())
		if !ok || orig != filepath.Base(abs) || e.IsDir() {
			continue
		}
		p := filepath.Join(filepath.Dir(abs), e.Name())
		if h, _, err := HashFile(p); err == nil && h == sha {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}
