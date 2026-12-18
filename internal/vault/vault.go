// Package vault implements the immutable, content-addressed snapshot store
// under DATA_DIR/history and atomic file writes into device folders.
package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Vault is rooted at DATA_DIR/history.
type Vault struct {
	Root string
	// Fallback is an optional read-only history root consulted when a file is
	// not under Root (used by `savehub simulate` to read real history without
	// writing to it).
	Fallback string
}

// readPath returns the existing location of rel (Root first, then Fallback).
func (v *Vault) readPath(rel string) (string, error) {
	p, err := v.Abs(rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(p); err != nil && v.Fallback != "" {
		if fp, ferr := SafeJoin(v.Fallback, rel); ferr == nil {
			if _, serr := os.Stat(fp); serr == nil {
				return fp, nil
			}
		}
	}
	return p, nil
}

// HashFile returns the SHA-256 and size of a file.
func HashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// HashBytes hashes an in-memory buffer.
func HashBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Put stores data at rel (relative to Root) if not already present. Existing
// history files are never overwritten; an existing file with different content
// is an integrity error.
func (v *Vault) Put(rel string, data []byte) error {
	dst, err := v.Abs(rel)
	if err != nil {
		return err
	}
	want := HashBytes(data)
	if _, err := os.Stat(dst); err == nil {
		got, _, herr := HashFile(dst)
		if herr != nil {
			return herr
		}
		if got != want {
			return fmt.Errorf("history file %s exists with different content (expected %s, found %s)", rel, want, got)
		}
		return nil
	}
	if err := writeAtomic(dst, data, ".savehub-stage-"); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		os.Chmod(dst, 0o444) // immutable by convention
	}
	return nil
}

// Abs resolves a history-relative path, refusing anything that escapes Root.
func (v *Vault) Abs(rel string) (string, error) {
	return SafeJoin(v.Root, rel)
}

// SafeJoin joins a slash-separated relative path under root, rejecting escapes.
func SafeJoin(root, rel string) (string, error) {
	clean := path.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
	if clean == "/" {
		return "", fmt.Errorf("empty path")
	}
	return filepath.Join(root, filepath.FromSlash(clean[1:])), nil
}

// Exists verifies a history file exists and (if sha given) matches it.
func (v *Vault) Exists(rel, sha string) bool {
	p, err := v.readPath(rel)
	if err != nil {
		return false
	}
	if sha == "" {
		_, err := os.Stat(p)
		return err == nil
	}
	got, _, err := HashFile(p)
	return err == nil && got == sha
}

// ReadFile reads a history file.
func (v *Vault) ReadFile(rel string) ([]byte, error) {
	p, err := v.readPath(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// BatteryPath is the storage path of a battery save revision.
func BatteryPath(system, gameDir, sha, ext string) string {
	return path.Join(system, gameDir, "battery", sha+ext)
}

// StatePath is the storage path of a save-state revision.
func StatePath(system, gameDir, core string, slot int, sha, ext string) string {
	return path.Join(system, gameDir, "state", safeSeg(core), strconv.Itoa(slot), sha+ext)
}

// PartPath is the storage path of a companion file revision (RTC, extra memory card, ...).
func PartPath(system, gameDir, part, sha, ext string) string {
	return path.Join(system, gameDir, "parts", safeSeg(part), sha+ext)
}

// ThumbPath is the storage path of a save-state thumbnail.
func ThumbPath(system, gameDir, sha string) string {
	return path.Join(system, gameDir, "thumbs", sha+".png")
}

// RawPath stores device-native bytes when a converter changed them on ingest.
func RawPath(system, gameDir, sha, ext string) string {
	return path.Join(system, gameDir, "raw", sha+ext)
}

func safeSeg(s string) string {
	if s == "" {
		return "_"
	}
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 {
			return '_'
		}
		return r
	}, s)
}

// AtomicWrite writes data to dst via a temp file in the same directory followed
// by rename. The temp name matches Syncthing's internal temp pattern, which
// Syncthing always ignores, so a half-written file is never transferred.
func AtomicWrite(dst string, data []byte) error {
	return writeAtomic(dst, data, ".syncthing.savehub-")
}

// WriteAtomic writes data to dst via a temp file using the given temp prefix
// followed by fsync and rename.
func WriteAtomic(dst string, data []byte, prefix string) error {
	return writeAtomic(dst, data, prefix)
}

func writeAtomic(dst string, data []byte, prefix string) error {
	dir, base := filepath.Split(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, prefix+base+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
