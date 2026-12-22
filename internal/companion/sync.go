package companion

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/vault"
)

// SyncFileInfo describes one save file present in a device's folder on the hub.
type SyncFileInfo struct {
	RelPath string `json:"rel_path"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Mtime   int64  `json:"mtime"`
	// Conflicts are the hashes of versions set aside beside this file until
	// someone chooses. A device holding one of them leaves its copy alone, and
	// takes the hub's once it is no longer listed. Never null, so clients can
	// tell a hub that reports them from an older one.
	Conflicts []string `json:"conflicts"`
}

// UploadResult describes how WriteDirectUpload stored an incoming file.
type UploadResult struct {
	WrittenRel string
	SHA256     string
	HubSHA256  string
	Unchanged  bool
	Conflict   bool
}

// CleanDirectRelPath validates and normalizes a device-relative slash path.
func CleanDirectRelPath(raw string) (string, error) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if s == "" || strings.ContainsRune(s, 0) {
		return "", errors.New("path is required")
	}
	if strings.HasPrefix(s, "/") || (len(s) >= 2 && s[1] == ':') {
		return "", fmt.Errorf("path %q must be relative", raw)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("invalid path %q", raw)
		}
	}
	clean := path.Clean(s)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("invalid path %q", raw)
	}
	if adapter.IsIgnored(clean) {
		return "", fmt.Errorf("ignored path %q", raw)
	}
	if _, isConflict := adapter.StripSyncConflict(clean); isConflict {
		return "", fmt.Errorf("conflict copy path %q cannot be uploaded directly", raw)
	}
	return clean, nil
}

// hashCache remembers file hashes by path, size and mtime, so the app's
// background polls don't re-read every save on the hub.
var hashCache = struct {
	sync.Mutex
	m map[string]cachedEntry
}{m: map[string]cachedEntry{}}

type cachedEntry struct {
	size  int64
	mtime int64
	sha   string
}

func cachedHash(p string, info fs.FileInfo) (string, int64, error) {
	size, mtime := info.Size(), info.ModTime().UnixNano()
	hashCache.Lock()
	e, ok := hashCache.m[p]
	hashCache.Unlock()
	if ok && e.size == size && e.mtime == mtime {
		return e.sha, size, nil
	}
	sha, n, err := vault.HashFile(p)
	if err != nil {
		return "", 0, err
	}
	hashCache.Lock()
	if len(hashCache.m) > 200_000 {
		hashCache.m = map[string]cachedEntry{}
	}
	hashCache.m[p] = cachedEntry{size: n, mtime: mtime, sha: sha}
	hashCache.Unlock()
	return sha, n, nil
}

// ListDeviceFiles walks a device root directory and hashes all non-ignored save files.
func ListDeviceFiles(root string) ([]SyncFileInfo, error) {
	out := []SyncFileInfo{}
	copies := map[string][]string{}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && adapter.IsIgnored(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if adapter.IsIgnored(rel) {
			return nil
		}
		orig, isConflict := adapter.StripSyncConflict(rel)
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		sha, size, herr := cachedHash(p, info)
		if herr != nil {
			return nil
		}
		if isConflict {
			copies[orig] = append(copies[orig], sha)
			return nil
		}
		out = append(out, SyncFileInfo{
			RelPath: rel,
			SHA256:  sha,
			Size:    size,
			Mtime:   info.ModTime().Unix(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Conflicts = copies[out[i].RelPath]; out[i].Conflicts == nil {
			out[i].Conflicts = []string{}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

// WriteDirectUpload writes an uploaded save atomically inside root. If root
// already holds a different revision and baseSHA does not match it, the upload
// is written as a .sync-conflict-*-ANDROID sibling so neither copy is lost.
func WriteDirectUpload(root, rel string, data []byte, mtime int64, baseSHA string) (UploadResult, error) {
	if len(data) == 0 {
		return UploadResult{}, errors.New("empty 0-byte upload rejected")
	}
	clean, err := CleanDirectRelPath(rel)
	if err != nil {
		return UploadResult{}, err
	}
	abs, err := vault.SafeJoin(root, clean)
	if err != nil {
		return UploadResult{}, err
	}
	incomingSHA := vault.HashBytes(data)

	var existingSHA string
	if _, err := os.Stat(abs); err == nil {
		sha, _, herr := vault.HashFile(abs)
		if herr != nil {
			return UploadResult{}, herr
		}
		existingSHA = sha
	} else if !errors.Is(err, os.ErrNotExist) {
		return UploadResult{}, err
	}

	if existingSHA == incomingSHA {
		return UploadResult{
			WrittenRel: clean,
			SHA256:     incomingSHA,
			HubSHA256:  existingSHA,
			Unchanged:  true,
		}, nil
	}

	if existingSHA != "" && !strings.EqualFold(strings.TrimSpace(baseSHA), existingSHA) {
		// Sent before and still waiting: one copy is enough.
		if same := vault.ConflictCopiesOf(abs, incomingSHA); len(same) > 0 {
			return UploadResult{
				WrittenRel: path.Join(path.Dir(clean), filepath.Base(same[0])),
				SHA256:     incomingSHA,
				HubSHA256:  existingSHA,
				Conflict:   true,
			}, nil
		}
		conflictRel, conflictAbs, err := nextConflictPath(root, clean)
		if err != nil {
			return UploadResult{}, err
		}
		if err := vault.WriteAtomic(conflictAbs, data, ".savehub-stage-"); err != nil {
			return UploadResult{}, err
		}
		if mtime > 0 {
			t := time.Unix(mtime, 0)
			_ = os.Chtimes(conflictAbs, t, t)
		}
		return UploadResult{
			WrittenRel: conflictRel,
			SHA256:     incomingSHA,
			HubSHA256:  existingSHA,
			Conflict:   true,
		}, nil
	}

	if err := vault.WriteAtomic(abs, data, ".savehub-stage-"); err != nil {
		return UploadResult{}, err
	}
	if mtime > 0 {
		t := time.Unix(mtime, 0)
		_ = os.Chtimes(abs, t, t)
	}
	return UploadResult{
		WrittenRel: clean,
		SHA256:     incomingSHA,
		HubSHA256:  existingSHA,
	}, nil
}

func nextConflictPath(root, cleanRel string) (string, string, error) {
	dir := path.Dir(cleanRel)
	base := path.Base(cleanRel)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem, ext = base, ""
	}
	now := time.Now().UTC()
	for i := 0; i < 60; i++ {
		ts := now.Add(time.Duration(i) * time.Second).Format("20060102-150405")
		name := fmt.Sprintf("%s.sync-conflict-%s-ANDROID%s", stem, ts, ext)
		rel := name
		if dir != "." && dir != "" {
			rel = path.Join(dir, name)
		}
		abs, err := vault.SafeJoin(root, rel)
		if err != nil {
			return "", "", err
		}
		if _, err := os.Stat(abs); errors.Is(err, os.ErrNotExist) {
			return rel, abs, nil
		}
	}
	return "", "", errors.New("could not allocate unique conflict filename")
}
