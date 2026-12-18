package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"savehub/internal/adapter"
	"savehub/internal/db"
	"savehub/internal/formats"
	"savehub/internal/vault"
)

// CleanupItem is a save file on a device for a game the device no longer syncs.
type CleanupItem struct {
	Path      string `json:"path"`
	GameID    string `json:"game_id"`
	GameTitle string `json:"game_title"`
	SystemID  string `json:"system_id"`
	SaveType  string `json:"save_type"`
	Size      int64  `json:"size"`
	Mtime     int64  `json:"mtime"`
	InHistory bool   `json:"in_history"` // this exact content is already in the vault
}

// CleanupResult reports what a cleanup removed or kept.
type CleanupResult struct {
	Removed []string          `json:"removed"`
	Kept    map[string]string `json:"kept"` // path → reason
}

type cleanupVictim struct {
	abs, rel string
	mt       adapter.Match
	game     db.Game
	key      db.SaveKey
	data     []byte
	canon    []byte
	mtime    int64
}

// unsyncedFiles walks a device and returns save files of games whose policy
// no longer syncs that save type to it. Thumbnails and conflict copies are
// left alone. Requires e.mu.
func (e *Engine) unsyncedFiles(ctx context.Context, deviceID string) ([]cleanupVictim, error) {
	d, m, ok := e.device(deviceID)
	if !ok {
		return nil, fmt.Errorf("unknown device %q", deviceID)
	}
	subs, err := db.ListSubscriptions(ctx, e.store.DB, deviceID)
	if err != nil {
		return nil, err
	}
	root := e.DeviceRoot(d)
	var out []cleanupVictim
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
		res, err := ResolveMatches(ctx, e.store.DB, all)
		if err != nil || !res.Found {
			return nil // unmatched files are never in history: keep them
		}
		mt, g := res.Match, res.Game
		pol := db.EffectivePolicy(subs, deviceID, g)
		key := db.SaveKey{GameID: g.ID, SaveType: mt.SaveType(), CoreName: mt.CoreName(), Slot: mt.Slot}
		if key.SaveType == db.SaveBattery {
			key.Slot = db.SlotBattery
		}
		if (key.SaveType == db.SaveBattery && pol.Battery) || (key.SaveType == db.SaveState && pol.States) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			return nil
		}
		canon, err := e.toCanonical(mt.Adapter, convType(key), data)
		if err != nil {
			return nil
		}
		if key.SaveType == db.SaveState {
			key.CoreName = db.WithFormat(key.CoreName, formats.StateFormat(canon))
		}
		st, err := de.Info()
		if err != nil {
			return nil
		}
		out = append(out, cleanupVictim{abs: p, rel: rel, mt: mt, game: g, key: key, data: data, canon: canon, mtime: st.ModTime().Unix()})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

// CleanupPreview lists files a cleanup of this device would remove.
func (e *Engine) CleanupPreview(ctx context.Context, deviceID string) ([]CleanupItem, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	vs, err := e.unsyncedFiles(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	items := []CleanupItem{}
	for _, v := range vs {
		sha := vault.HashBytes(v.canon)
		rev, err := db.GetRevision(ctx, e.store.DB, v.key, sha)
		items = append(items, CleanupItem{
			Path: v.rel, GameID: v.game.ID, GameTitle: v.game.CanonicalStem, SystemID: v.game.SystemID, SaveType: v.key.SaveType,
			Size: int64(len(v.data)), Mtime: v.mtime, InHistory: err == nil && e.vault.Exists(rev.StoragePath, sha),
		})
	}
	return items, nil
}

// CleanupUnsynced removes save files of games the device no longer syncs.
// Every file is snapshotted into history and verified there before it is
// deleted; anything that cannot be verified is kept. With only non-nil, just
// those paths are considered.
func (e *Engine) CleanupUnsynced(ctx context.Context, deviceID string, only []string) (CleanupResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.DryRun {
		return CleanupResult{}, fmt.Errorf("DRY_RUN is enabled; cleanup is disabled")
	}
	return e.cleanupLocked(ctx, deviceID, only)
}

func (e *Engine) cleanupLocked(ctx context.Context, deviceID string, only []string) (CleanupResult, error) {
	res := CleanupResult{Removed: []string{}, Kept: map[string]string{}}
	d, _, ok := e.device(deviceID)
	if !ok {
		return res, fmt.Errorf("unknown device %q", deviceID)
	}
	vs, err := e.unsyncedFiles(ctx, deviceID)
	if err != nil {
		return res, err
	}
	want := map[string]bool{}
	for _, p := range only {
		want[p] = true
	}
	root := e.DeviceRoot(d)
	for _, v := range vs {
		if only != nil && !want[v.rel] {
			continue
		}
		rev, err := e.snapshot(ctx, d, v.mt.Adapter, v.game, v.key, v.data, v.canon, v.mtime,
			map[string]any{"source_path": v.rel, "note": "snapshotted before cleanup"})
		if err != nil || !e.vault.Exists(rev.StoragePath, vault.HashBytes(v.canon)) {
			res.Kept[v.rel] = "could not verify a copy in history"
			e.log.Warn("cleanup: not verified in history; keeping file", "path", v.rel, "err", err)
			continue
		}
		// The file may have changed while we were snapshotting it.
		if now, err := os.ReadFile(v.abs); err != nil || vault.HashBytes(now) != vault.HashBytes(v.data) {
			res.Kept[v.rel] = "file changed during cleanup"
			continue
		}
		if err := os.Remove(v.abs); err != nil {
			res.Kept[v.rel] = err.Error()
			continue
		}
		if v.key.SaveType == db.SaveState && v.mt.Adapter.StateThumbTemplate != "" {
			if trel, err := v.mt.Render(v.mt.Adapter.StateThumbTemplate); err == nil {
				os.Remove(filepath.Join(root, filepath.FromSlash(trel)))
			}
		}
		db.DeletePathState(ctx, e.store.DB, deviceID, v.rel)
		e.store.DB.ExecContext(ctx, `DELETE FROM device_sync_state WHERE device_id=? AND game_id=? AND save_type=? AND core_name=? AND slot=?`,
			deviceID, v.key.GameID, v.key.SaveType, v.key.CoreName, v.key.Slot)
		e.remember(deviceID, v.rel, nil)
		e.hintScan(d, v.rel)
		res.Removed = append(res.Removed, v.rel)
		e.log.Info("cleanup: removed device file (verified in history)", "device", deviceID, "path", v.rel)
	}
	return res, nil
}
