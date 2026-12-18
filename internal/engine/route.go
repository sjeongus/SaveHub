package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/db"
	"savehub/internal/vault"
)

// reconcile pushes the active revision of key to every subscribed device that
// does not already hold it. It is idempotent and is the single fan-out path
// used after promotion, conflict resolution, rollback and subscription changes.
// forceRel ("device|rel") allows overwriting one specific device path after its
// current content has been snapshotted (used when resolving a conflict).
func (e *Engine) reconcile(ctx context.Context, key db.SaveKey, forceRel string) error {
	open, err := db.OpenConflictsForKey(ctx, e.store.DB, key)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		e.log.Info("fan-out paused: open conflicts", "key", key.String(), "open", len(open))
		return nil
	}
	active, err := db.GetActive(ctx, e.store.DB, key)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	rev, err := db.GetRevision(ctx, e.store.DB, key, active.ActiveSHA256)
	if err != nil {
		return fmt.Errorf("active revision %s missing: %w", short(active.ActiveSHA256), err)
	}
	game, err := db.GetGame(ctx, e.store.DB, key.GameID)
	if err != nil {
		return err
	}
	canonical, err := e.vault.ReadFile(rev.StoragePath)
	if err != nil {
		return fmt.Errorf("read history %s: %w", rev.StoragePath, err)
	}
	if vault.HashBytes(canonical) != rev.SHA256 {
		return fmt.Errorf("history integrity failure for %s", rev.StoragePath)
	}
	subs, err := db.ListSubscriptions(ctx, e.store.DB, "")
	if err != nil {
		return err
	}
	adapters, err := db.AdaptersForSystem(ctx, e.store.DB, game.SystemID)
	if err != nil {
		return err
	}
	for _, a := range adapters {
		d, _, ok := e.device(a.DeviceID)
		if !ok {
			continue
		}
		pol := db.EffectivePolicy(subs, d.ID, game)
		if !targets(a, key, rev, pol) {
			continue
		}
		if err := e.pushTo(ctx, d, a, game, key, rev, canonical, forceRel); err != nil {
			e.log.Error("push failed", "device", d.ID, "key", key.String(), "err", err)
		}
	}
	return nil
}

// targets decides whether adapter a should receive revision rev.
func targets(a db.Adapter, key db.SaveKey, rev db.Revision, pol db.Policy) bool {
	if key.SaveType == db.SaveBattery {
		return pol.Battery
	}
	if !pol.States || a.StateTemplate == "" {
		return false
	}
	// Save states are only portable to the exact same core (and version when pinned).
	if a.CoreName != key.CoreName {
		return false
	}
	if a.CoreVersion != "" && a.CoreVersion != rev.CoreVersion {
		return false
	}
	return true
}

// pushTo writes rev to one device adapter path with an atomic rename.
// It never overwrites content that SaveHub has not seen: if the target holds
// unknown bytes, the file is queued for ingestion instead (which will promote
// it or open a conflict).
func (e *Engine) pushTo(ctx context.Context, d db.Device, a db.Adapter, game db.Game, key db.SaveKey, rev db.Revision, canonical []byte, forceRel string) error {
	stem, err := db.DeviceStem(ctx, e.store.DB, d.ID, game.ID)
	if err != nil {
		return err
	}
	tmpl := a.BatteryTemplate
	if key.SaveType == db.SaveState {
		tmpl = a.StateTemplate
	}
	if stem == "" {
		stem = e.discoverStem(ctx, d, a, game, tmpl, key.Slot)
	}
	rel, err := adapter.Render(tmpl, a.BatteryExt, a.CoreName, stem, key.Slot)
	if err != nil {
		return err
	}
	abs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel))
	data, err := e.fromCanonical(a, key.SaveType, canonical)
	if err != nil {
		return fmt.Errorf("converter %s: %w", a.ConverterID, err)
	}
	fileSHA := vault.HashBytes(data)
	sync, err := db.GetSyncState(ctx, e.store.DB, d.ID, key)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}

	if existing, err := os.ReadFile(abs); err == nil {
		exSHA := vault.HashBytes(existing)
		if exSHA == fileSHA {
			if sync.LastSyncedSHA256 != rev.SHA256 && !e.cfg.DryRun {
				return db.SetSyncState(ctx, e.store.DB, d.ID, key, rev.SHA256, fileSHA)
			}
			return nil
		}
		forced := forceRel == cacheKey(d.ID, rel)
		// An empty file holds no data (emulators often create empty .srm files).
		known := exSHA == sync.LastPushedFileSHA256 || exSHA == sync.LastSyncedSHA256 || len(existing) == 0
		if !known && !forced {
			e.log.Warn("target holds un-ingested content; not overwriting", "device", d.ID, "path", rel)
			e.q.add(d.ID, rel)
			return nil
		}
		if forced && !e.cfg.DryRun {
			// Zero data loss: snapshot what is there before replacing it.
			canon, err := e.toCanonical(a, key.SaveType, existing)
			if err != nil {
				return err
			}
			mtime := time.Now().Unix()
			if st, err := os.Stat(abs); err == nil {
				mtime = st.ModTime().Unix()
			}
			if _, err := e.snapshot(ctx, d, a, game, key, existing, canon, mtime,
				map[string]any{"source_path": rel, "source_core": a.CoreName, "note": "snapshotted before conflict resolution overwrite"}); err != nil {
				return fmt.Errorf("pre-overwrite snapshot: %w", err)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if e.cfg.DryRun {
		e.log.Info("DRY-RUN would push", "device", d.ID, "path", rel, "sha", short(rev.SHA256))
		return nil
	}
	if ok, why := e.ready(ctx, d); !ok {
		e.deferPush(d.ID, why)
		return nil
	}
	if err := vault.AtomicWrite(abs, data); err != nil {
		return err
	}
	if key.SaveType == db.SaveState && rev.ThumbnailPath != "" && a.StateThumbTemplate != "" {
		if trel, err := adapter.Render(a.StateThumbTemplate, a.BatteryExt, a.CoreName, stem, key.Slot); err == nil {
			if img, err := e.vault.ReadFile(rev.ThumbnailPath); err == nil {
				tabs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(trel))
				if err := vault.AtomicWrite(tabs, img); err == nil {
					e.rememberPath(d.ID, trel)
				}
			}
		}
	}
	if err := db.SetSyncState(ctx, e.store.DB, d.ID, key, rev.SHA256, fileSHA); err != nil {
		return err
	}
	e.rememberPath(d.ID, rel)
	e.log.Info("pushed", "device", d.ID, "path", rel, "sha", short(rev.SHA256))
	e.hintScan(d, rel)
	return nil
}

// hintScan asks Syncthing to rescan the pushed path right away (best effort).
func (e *Engine) hintScan(d db.Device, rel string) {
	if e.st == nil || d.SyncthingFolderID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := e.st.Scan(ctx, d.SyncthingFolderID, rel); err != nil {
			e.log.Debug("syncthing scan hint failed", "folder", d.SyncthingFolderID, "err", err)
		}
	}()
}

// ReconcileAll re-runs fan-out for every active save (startup, subscription changes).
func (e *Engine) ReconcileAll(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.readyMu.Lock()
	e.deferred = map[string]string{} // re-populated by pushes that still cannot happen
	e.readyMu.Unlock()
	return e.reconcileWhere(ctx, func(db.ActiveSave) bool { return true })
}

func (e *Engine) reconcileWhere(ctx context.Context, keep func(db.ActiveSave) bool) error {
	all, err := db.ActiveForGame(ctx, e.store.DB, "")
	if err != nil {
		return err
	}
	for _, a := range all {
		if !keep(a) {
			continue
		}
		if err := e.reconcile(ctx, a.SaveKey, ""); err != nil {
			e.log.Error("reconcile", "key", a.SaveKey.String(), "err", err)
		}
	}
	return nil
}

// discoverStem finds which of the game's known stems (canonical + aliases) the
// device already uses for this adapter, by looking for an existing battery
// save or state. Falls back to the canonical stem. Prevents creating a second
// file under a different name when the device uses an alias ROM filename.
func (e *Engine) discoverStem(ctx context.Context, d db.Device, a db.Adapter, game db.Game, tmpl string, slot int) string {
	stems, err := db.StemsForGame(ctx, e.store.DB, game)
	if err != nil || len(stems) == 0 {
		return game.CanonicalStem
	}
	root := e.DeviceRoot(d)
	probe := func(t string, s int) string {
		for _, stem := range stems {
			if rel, err := adapter.Render(t, a.BatteryExt, a.CoreName, stem, s); err == nil {
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
					return stem
				}
			}
		}
		return ""
	}
	// Same file first, then the battery save as a hint for states (and vice versa).
	if s := probe(tmpl, slot); s != "" {
		return s
	}
	if s := probe(a.BatteryTemplate, db.SlotBattery); s != "" {
		return s
	}
	return game.CanonicalStem
}
