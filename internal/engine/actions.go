package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/db"
	"savehub/internal/vault"
)

// Conflict resolution actions.
const (
	ActionKeepActive   = "keep_active"
	ActionKeepIncoming = "keep_incoming"
	ActionBranch       = "branch"
)

// ResolveResult reports what a resolution did.
type ResolveResult struct {
	ConflictID int64  `json:"conflict_id"`
	Status     string `json:"status"`
	ActiveSHA  string `json:"active_sha256,omitempty"`
	BranchGame string `json:"branch_game_id,omitempty"`
}

// ResolveConflict applies a user decision to an open conflict.
//
//   - keep_active:   the vault keeps its active revision; the device's divergent
//     file is snapshotted (already done at ingest) and replaced by the active one.
//   - keep_incoming: the incoming revision becomes active and fans out.
//   - branch:        the incoming revision becomes the active save of a new
//     sibling game "<stem> [branch <device> <date>]" (not pushed anywhere until
//     subscribed); the device is returned to the active revision.
func (e *Engine) ResolveConflict(ctx context.Context, id int64, action string) (ResolveResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.DryRun {
		return ResolveResult{}, fmt.Errorf("DRY_RUN is enabled; resolutions are disabled")
	}
	c, err := db.GetConflict(ctx, e.store.DB, id)
	if err != nil {
		return ResolveResult{}, err
	}
	if c.Status != db.StatusOpen {
		return ResolveResult{}, fmt.Errorf("conflict %d is already %s", id, c.Status)
	}
	key := c.SaveKey
	incoming, err := db.GetRevision(ctx, e.store.DB, key, c.IncomingSHA256)
	if err != nil {
		return ResolveResult{}, fmt.Errorf("incoming revision: %w", err)
	}
	if !e.vault.Exists(incoming.StoragePath, incoming.SHA256) {
		return ResolveResult{}, fmt.Errorf("incoming revision missing from history; refusing to act")
	}
	d, m, ok := e.device(c.DeviceID)
	if !ok {
		return ResolveResult{}, fmt.Errorf("device %s no longer exists", c.DeviceID)
	}

	// The device path that holds (or should hold) this save.
	targetRel := c.IncomingPath
	if targetRel != "" {
		if orig, isCopy := adapter.StripSyncConflict(targetRel); isCopy {
			targetRel = orig
		}
	}
	res := ResolveResult{ConflictID: id}

	// For a divergent file sitting at the device's normal path, record that the
	// device holds the (snapshotted) incoming revision. That marks the bytes as
	// known, so fan-out may replace them with the active revision, even if
	// that happens later because other conflicts on this save are still open.
	markDeviceHoldsIncoming := func(tx db.DBTX) error {
		if c.Reason == db.ReasonSyncthingConflict || targetRel == "" {
			return nil
		}
		return e.markPathTx(ctx, tx, d.ID, targetRel, key, e.diskSHA(d, targetRel), incoming.SHA256)
	}

	switch action {
	case ActionKeepActive:
		res.Status = db.StatusKeepActive
		err := e.store.InTx(ctx, func(tx *sql.Tx) error {
			if err := markDeviceHoldsIncoming(tx); err != nil {
				return err
			}
			return db.ResolveConflict(ctx, tx, id, res.Status)
		})
		if err != nil {
			return res, err
		}
	case ActionKeepIncoming:
		if c.Reason == db.ReasonFailedValidation {
			return res, fmt.Errorf("incoming revision failed validation; use the timeline to roll back explicitly if you really want it")
		}
		res.Status = db.StatusKeepIncoming
		err := e.store.InTx(ctx, func(tx *sql.Tx) error {
			if err := db.SetActive(ctx, tx, key, incoming.SHA256); err != nil {
				return err
			}
			if c.Reason == db.ReasonDiverged {
				// The device already holds incoming at its normal path.
				if err := e.markPathTx(ctx, tx, d.ID, targetRel, key, e.diskSHA(d, targetRel), incoming.SHA256); err != nil {
					return err
				}
			}
			return db.ResolveConflict(ctx, tx, id, res.Status)
		})
		if err != nil {
			return res, err
		}
		if g, err := db.GetGame(ctx, e.store.DB, key.GameID); err == nil {
			if data, err := e.vault.ReadFile(incoming.StoragePath); err == nil {
				e.materialize(g, key, incoming, data)
			}
		}
	case ActionBranch:
		res.Status = db.StatusBranched
		game, err := db.GetGame(ctx, e.store.DB, key.GameID)
		if err != nil {
			return res, err
		}
		stem := fmt.Sprintf("%s [branch %s %s]", game.CanonicalStem, c.DeviceID, time.Unix(c.CreatedAt, 0).Format("2006-01-02 1504"))
		err = e.store.InTx(ctx, func(tx *sql.Tx) error {
			bid, err := NewGameID(ctx, tx, game.SystemID, stem)
			if err != nil {
				return err
			}
			res.BranchGame = bid
			if err := db.InsertGame(ctx, tx, db.Game{ID: bid, SystemID: game.SystemID, CanonicalStem: stem, CoverPath: game.CoverPath}); err != nil {
				return err
			}
			br := incoming
			br.GameID = bid
			br.MetadataJSON = mergeMeta(br.MetadataJSON, map[string]any{"branched_from": game.ID, "conflict_id": id})
			if _, err := db.InsertRevision(ctx, tx, br); err != nil {
				return err
			}
			bkey := key
			bkey.GameID = bid
			if err := db.SetActive(ctx, tx, bkey, br.SHA256); err != nil {
				return err
			}
			if err := markDeviceHoldsIncoming(tx); err != nil {
				return err
			}
			return db.ResolveConflict(ctx, tx, id, res.Status)
		})
		if err != nil {
			return res, err
		}
	default:
		return res, fmt.Errorf("unknown action %q", action)
	}

	// A Syncthing conflict copy has served its purpose once snapshotted.
	if c.Reason == db.ReasonSyncthingConflict && c.IncomingPath != "" {
		e.removeConflictCopy(ctx, d, m, c)
	}

	if action == ActionKeepIncoming && c.Reason == db.ReasonSyncthingConflict && targetRel != "" {
		// The device's normal path holds the losing side; replace it (after snapshot).
		e.reconcileForce(ctx, key, d.ID, targetRel)
	} else if action != ActionKeepIncoming && targetRel != "" && c.Reason != db.ReasonSyncthingConflict {
		// Return the device to the active revision, snapshotting its divergent file first.
		e.reconcileForce(ctx, key, d.ID, targetRel)
	} else if err := e.reconcile(ctx, key, ""); err != nil {
		e.log.Error("reconcile after resolve", "err", err)
	}
	if a, err := db.GetActive(ctx, e.store.DB, key); err == nil {
		res.ActiveSHA = a.ActiveSHA256
	}
	e.log.Info("conflict resolved", "conflict", id, "status", res.Status, "branch", res.BranchGame)
	return res, nil
}

func (e *Engine) reconcileForce(ctx context.Context, key db.SaveKey, device, rel string) {
	if err := e.reconcile(ctx, key, cacheKey(device, rel)); err != nil {
		e.log.Error("reconcile after resolve", "err", err)
	}
}

// diskSHA hashes a device file ("" if unreadable).
func (e *Engine) diskSHA(d db.Device, rel string) string {
	if rel == "" {
		return ""
	}
	sha, _, err := vault.HashFile(filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return sha
}

// removeConflictCopy deletes a *.sync-conflict-* file after making sure its
// current bytes are in history.
func (e *Engine) removeConflictCopy(ctx context.Context, d db.Device, m *adapter.Matcher, c db.Conflict) {
	abs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(c.IncomingPath))
	data, err := os.ReadFile(abs)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		e.log.Warn("read conflict copy", "err", err)
		return
	}
	mt, ok := m.Match(c.IncomingPath)
	if !ok {
		return
	}
	canon, err := e.toCanonical(mt.Adapter, convType(c.SaveKey), data)
	if err != nil {
		return
	}
	if vault.HashBytes(canon) != c.IncomingSHA256 {
		game, err := db.GetGame(ctx, e.store.DB, c.GameID)
		if err != nil {
			return
		}
		if _, err := e.snapshot(ctx, d, mt.Adapter, game, c.SaveKey, data, canon, time.Now().Unix(),
			map[string]any{"source_path": c.IncomingPath, "note": "conflict copy changed before cleanup"}); err != nil {
			e.log.Warn("snapshot conflict copy before delete failed; keeping file", "err", err)
			return
		}
	}
	if err := os.Remove(abs); err != nil {
		e.log.Warn("remove conflict copy", "err", err)
		return
	}
	e.remember(d.ID, c.IncomingPath, nil)
	e.log.Info("removed resolved sync-conflict copy", "device", d.ID, "path", c.IncomingPath)
	e.hintScan(d, c.IncomingPath)
}

// Rollback makes an older revision active again and re-pushes it.
func (e *Engine) Rollback(ctx context.Context, key db.SaveKey, sha string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.DryRun {
		return fmt.Errorf("DRY_RUN is enabled; rollback is disabled")
	}
	open, err := db.OpenConflictsForKey(ctx, e.store.DB, key)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		return fmt.Errorf("resolve the %d open conflict(s) for this save first", len(open))
	}
	rev, err := db.GetRevision(ctx, e.store.DB, key, sha)
	if err != nil {
		return err
	}
	var meta map[string]any
	json.Unmarshal([]byte(rev.MetadataJSON), &meta)
	if _, bad := meta["validation_error"]; bad {
		return fmt.Errorf("revision failed validation (%v); refusing to roll back to it", meta["validation_error"])
	}
	if !e.vault.Exists(rev.StoragePath, sha) {
		return fmt.Errorf("revision file missing or corrupt in history")
	}
	if err := db.SetActive(ctx, e.store.DB, key, sha); err != nil {
		return err
	}
	if g, err := db.GetGame(ctx, e.store.DB, key.GameID); err == nil {
		if data, err := e.vault.ReadFile(rev.StoragePath); err == nil {
			e.materialize(g, key, rev, data)
		}
	}
	e.log.Info("rolled back", "key", key.String(), "sha", short(sha))
	return e.reconcile(ctx, key, "")
}

// SetSubscription stores a rule and applies it. With deleteFiles, saves that the
// device is no longer subscribed to are removed from its folder, but only after
// the device's copy and the active revision are verified to exist in history.
func (e *Engine) SetSubscription(ctx context.Context, s db.Subscription, deleteFiles bool) error {
	if s.DeviceID == "" || (s.SystemID == "" && s.GameID == "") {
		return fmt.Errorf("device_id and system_id or game_id are required")
	}
	if s.Mode != "" && s.Mode != "include" && s.Mode != "exclude" {
		return fmt.Errorf("mode must be include, exclude or empty")
	}
	if _, _, ok := e.device(s.DeviceID); !ok {
		return fmt.Errorf("unknown device %q", s.DeviceID)
	}
	e.mu.Lock()
	if e.cfg.DryRun {
		e.mu.Unlock()
		return fmt.Errorf("DRY_RUN is enabled; subscription changes are disabled")
	}
	if err := db.SetSubscription(ctx, e.store.DB, s); err != nil {
		e.mu.Unlock()
		return err
	}
	if deleteFiles {
		if err := e.purgeUnsubscribed(ctx, s.DeviceID); err != nil {
			e.log.Error("unsubscribe cleanup", "err", err)
		}
	}
	err := e.reconcileWhere(ctx, func(a db.ActiveSave) bool { return true })
	e.mu.Unlock()
	// Files already on the device for newly subscribed games get ingested.
	if _, rerr := e.RescanDevice(s.DeviceID, true); rerr != nil {
		e.log.Warn("rescan after subscription change", "err", rerr)
	}
	return err
}

// purgeUnsubscribed deletes save files of games the device is no longer
// subscribed to. Requires e.mu.
func (e *Engine) purgeUnsubscribed(ctx context.Context, deviceID string) error {
	d, m, ok := e.device(deviceID)
	if !ok {
		return nil
	}
	subs, err := db.ListSubscriptions(ctx, e.store.DB, deviceID)
	if err != nil {
		return err
	}
	root := e.DeviceRoot(d)
	type victim struct {
		abs, rel string
		mt       adapter.Match
		game     db.Game
		key      db.SaveKey
	}
	var victims []victim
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
			return nil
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
		victims = append(victims, victim{p, rel, mt, g, key})
		return nil
	})
	for _, v := range victims {
		data, err := os.ReadFile(v.abs)
		if err != nil || len(data) == 0 {
			continue
		}
		canon, err := e.toCanonical(v.mt.Adapter, convType(v.key), data)
		if err != nil {
			continue
		}
		st, _ := os.Stat(v.abs)
		if _, err := e.snapshot(ctx, d, v.mt.Adapter, v.game, v.key, data, canon, st.ModTime().Unix(),
			map[string]any{"source_path": v.rel, "note": "snapshotted before unsubscribe cleanup"}); err != nil {
			e.log.Warn("unsubscribe: snapshot failed; keeping file", "path", v.rel, "err", err)
			continue
		}
		if a, err := db.GetActive(ctx, e.store.DB, v.key); err == nil {
			rev, err := db.GetRevision(ctx, e.store.DB, v.key, a.ActiveSHA256)
			if err != nil || !e.vault.Exists(rev.StoragePath, a.ActiveSHA256) {
				e.log.Warn("unsubscribe: active revision not verified in history; keeping file", "path", v.rel)
				continue
			}
		}
		if err := os.Remove(v.abs); err != nil {
			e.log.Warn("unsubscribe: remove failed", "path", v.rel, "err", err)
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
		e.log.Info("unsubscribe: removed device file (verified in history)", "device", deviceID, "path", v.rel)
	}
	return nil
}

func mergeMeta(js string, add map[string]any) string {
	m := map[string]any{}
	json.Unmarshal([]byte(js), &m)
	for k, v := range add {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// SubChange is one subscription edit applied as part of a batch.
type SubChange struct {
	Sub         db.Subscription `json:"sub"`
	ClearGames  bool            `json:"clear_games,omitempty"`  // with Sub.SystemID: drop per-game rules of that system first
	DeleteFiles bool            `json:"delete_files,omitempty"` // remove now-unsubscribed saves from the device (verified in history first)
}

// ApplySubscriptions writes a batch of subscription edits, then fans out once
// and rescans each affected device once ("Apply changes").
func (e *Engine) ApplySubscriptions(ctx context.Context, changes []SubChange) error {
	if e.cfg.DryRun {
		return fmt.Errorf("DRY_RUN is enabled; subscription changes are disabled")
	}
	e.mu.Lock()
	devices := map[string]bool{}
	purge := map[string]bool{}
	for _, c := range changes {
		s := c.Sub
		if s.DeviceID == "" || (s.SystemID == "" && s.GameID == "") {
			e.mu.Unlock()
			return fmt.Errorf("device_id and system_id or game_id are required")
		}
		if c.ClearGames && s.SystemID != "" {
			if _, err := e.store.DB.ExecContext(ctx, `DELETE FROM subscriptions WHERE device_id=? AND game_id IN (SELECT id FROM games WHERE system_id=?)`, s.DeviceID, s.SystemID); err != nil {
				e.mu.Unlock()
				return err
			}
		}
		if err := db.SetSubscription(ctx, e.store.DB, s); err != nil {
			e.mu.Unlock()
			return err
		}
		devices[s.DeviceID] = true
		if c.DeleteFiles {
			purge[s.DeviceID] = true
		}
	}
	for dev := range purge {
		if err := e.purgeUnsubscribed(ctx, dev); err != nil {
			e.log.Error("unsubscribe cleanup", "device", dev, "err", err)
		}
	}
	err := e.reconcileWhere(ctx, func(db.ActiveSave) bool { return true })
	e.mu.Unlock()
	for dev := range devices {
		if _, rerr := e.RescanDevice(dev, true); rerr != nil {
			e.log.Warn("rescan after apply", "device", dev, "err", rerr)
		}
	}
	return err
}
