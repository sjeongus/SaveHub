package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/db"
	"savehub/internal/formats"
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
	byDevice := map[string][]db.Adapter{}
	var order []string
	for _, a := range adapters {
		if _, seen := byDevice[a.DeviceID]; !seen {
			order = append(order, a.DeviceID)
		}
		byDevice[a.DeviceID] = append(byDevice[a.DeviceID], a)
	}
	for _, devID := range order {
		d, _, ok := e.device(devID)
		if !ok {
			continue
		}
		pol := db.EffectivePolicy(subs, d.ID, game)
		var cands []db.Adapter
		for _, a := range byDevice[devID] {
			if targets(a, key, rev, pol) {
				cands = append(cands, a)
			}
		}
		if key.SaveType == db.SaveBattery {
			cands = e.batteryTargets(ctx, d, cands, game, key, pol.PreferCore)
		} else if len(cands) > 0 {
			if ok, why := e.stateLineageFor(ctx, d.ID, key, active); !ok {
				e.log.Debug("state lineage not sent", "device", d.ID, "key", key.String(), "why", why)
				continue
			}
		}
		for _, a := range cands {
			if err := e.pushTo(ctx, d, a, game, key, rev, canonical, forceRel); err != nil {
				e.log.Error("push failed", "device", d.ID, "key", key.String(), "err", err)
			}
		}
	}
	return nil
}

// batteryTargets picks which of a device's adapters (cores) receive a battery
// save: every core folder that already holds a save for this game (or that
// SaveHub has written before); if none does, only the device's first adapter
// for the system (its default core). This avoids scattering copies into every
// core folder of a device with several cores for one system.
func (e *Engine) batteryTargets(ctx context.Context, d db.Device, cands []db.Adapter, game db.Game, key db.SaveKey, prefer string) []db.Adapter {
	if len(cands) <= 1 {
		return cands
	}
	var preferred *db.Adapter
	for i := range cands {
		if prefer != "" && cands[i].CoreName == prefer {
			preferred = &cands[i]
		}
	}
	known, _ := db.PathsForKey(ctx, e.store.DB, d.ID, key)
	knownSet := map[string]bool{}
	for _, k := range known {
		knownSet[k] = true
	}
	stems, _ := db.StemsForGame(ctx, e.store.DB, game)
	if ds, _ := db.DeviceStem(ctx, e.store.DB, d.ID, game.ID); ds != "" {
		stems = append([]string{ds}, stems...)
	}
	root := e.DeviceRoot(d)
	var out []db.Adapter
	for _, a := range cands {
		for _, stem := range stems {
			tmpl, ok := adapter.TemplateFor(a, key)
			if !ok {
				break
			}
			rel, err := adapter.RenderVars(tmpl, adapter.Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: stem, CRC: game.RomCRC32, Slot: db.SlotBattery})
			if err != nil {
				continue
			}
			if knownSet[rel] {
				out = append(out, a)
				break
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
				out = append(out, a)
				break
			}
		}
	}
	if preferred != nil {
		// Explicit "Play in <app>" choice: make sure the chosen app receives a
		// copy even if another core folder already holds an older save.
		already := false
		for _, a := range out {
			if a.CoreName == preferred.CoreName {
				already = true
				break
			}
		}
		if !already {
			out = append(out, *preferred)
		}
	}
	if len(out) == 0 {
		// No folder holds this game yet: use the device's preferred folder for
		// the system (highest priority, then registration order).
		best := cands[0]
		for _, a := range cands[1:] {
			if a.Priority > best.Priority {
				best = a
			}
		}
		return []db.Adapter{best}
	}
	return out
}

// targets decides whether adapter a should receive revision rev.
func targets(a db.Adapter, key db.SaveKey, rev db.Revision, pol db.Policy) bool {
	if key.SaveType == db.SaveBattery {
		if !pol.Battery {
			return false
		}
		_, ok := adapter.TemplateFor(a, key) // companions only go where the adapter defines that part
		return ok
	}
	if !pol.States || a.StateTemplate == "" {
		return false
	}
	// Save states are only portable to the exact same core (and version when pinned).
	if a.CoreName != db.CoreBase(key.CoreName) {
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
	tmpl, ok := adapter.TemplateFor(a, key)
	if !ok {
		return nil
	}
	// Prefer a stem whose file already exists in this core folder; then the
	// stem the device last used; then the canonical stem.
	stem := e.discoverStem(ctx, d, a, game, tmpl, key.Slot)
	if !e.stemExists(d, a, game, tmpl, stem, key.Slot) {
		if ds, err := db.DeviceStem(ctx, e.store.DB, d.ID, game.ID); err == nil && ds != "" {
			stem = ds
		}
	}
	rel, err := adapter.RenderVars(tmpl, adapter.Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: stem, CRC: game.RomCRC32, Slot: key.Slot})
	if err != nil {
		if strings.Contains(tmpl, "{crc32}") && game.RomCRC32 == "" {
			e.log.Warn("cannot place save: this frontend names folders by ROM CRC32 and the game has none recorded", "device", d.ID, "game", game.ID)
			return nil
		}
		return err
	}
	abs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel))
	current, _ := os.ReadFile(abs)
	if key.SaveType == db.SaveBattery && key.PartOf() == "" && len(current) > 0 &&
		formats.ValidBatterySize(game.SystemID, len(current)) && !formats.ValidBatterySize(game.SystemID, len(canonical)) {
		return fmt.Errorf("refusing to write a %d-byte %s battery save over a valid one: not a valid save size for that system", len(canonical), game.SystemID)
	}
	data, err := e.fromCanonical(a, convType(key), canonical, current)
	if err != nil {
		return fmt.Errorf("converter %s: %w", a.ConverterID, err)
	}
	fileSHA := vault.HashBytes(data)

	ps, psKnown, err := db.GetPathState(ctx, e.store.DB, d.ID, rel)
	if err != nil {
		return err
	}
	if existing, err := os.ReadFile(abs); err == nil {
		exSHA := vault.HashBytes(existing)
		if exSHA == fileSHA {
			if (!psKnown || ps.CanonicalSHA256 != rev.SHA256) && !e.cfg.DryRun {
				return e.markPath(ctx, d.ID, rel, key, fileSHA, rev.SHA256)
			}
			return nil
		}
		forced := forceRel == cacheKey(d.ID, rel)
		// Overwrite only bytes SaveHub knows at this exact path (it wrote or
		// ingested them, so they are in history). An empty file holds no data.
		known := (psKnown && exSHA == ps.FileSHA256) || len(existing) == 0
		if !known && !forced {
			e.log.Warn("target holds un-ingested content; not overwriting", "device", d.ID, "path", rel)
			e.q.add(d.ID, rel)
			return nil
		}
		if forced && !e.cfg.DryRun {
			// Zero data loss: snapshot what is there before replacing it.
			canon, err := e.toCanonical(a, convType(key), existing)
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
	if ok, why := e.ready(ctx, d, rel); !ok {
		e.deferPush(d.ID, why)
		return nil
	}
	if err := vault.AtomicWrite(abs, data); err != nil {
		return err
	}
	if key.SaveType == db.SaveState && rev.ThumbnailPath != "" && a.StateThumbTemplate != "" {
		if trel, err := adapter.RenderVars(a.StateThumbTemplate, adapter.Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: stem, CRC: game.RomCRC32, Slot: key.Slot}); err == nil {
			if img, err := e.vault.ReadFile(rev.ThumbnailPath); err == nil {
				tabs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(trel))
				if err := vault.AtomicWrite(tabs, img); err == nil {
					e.rememberPath(d.ID, trel)
				}
			}
		}
	}
	if err := e.markPath(ctx, d.ID, rel, key, fileSHA, rev.SHA256); err != nil {
		return err
	}
	e.rememberPath(d.ID, rel)
	e.log.Info("pushed", "device", d.ID, "path", rel, "sha", short(rev.SHA256))
	e.hintScan(d, rel)
	return nil
}

// hintScan asks Syncthing to rescan the pushed path right away (best effort).
func (e *Engine) hintScan(d db.Device, rel string) {
	if e.st == nil {
		return
	}
	f, ok := e.folderFor(d.ID, rel)
	if !ok {
		return
	}
	if f.sub != "" {
		rel = strings.TrimPrefix(strings.TrimPrefix(rel, f.sub), "/")
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := e.st.Scan(ctx, f.folderID, rel); err != nil {
			e.log.Debug("syncthing scan hint failed", "folder", f.folderID, "err", err)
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

func (e *Engine) stemExists(d db.Device, a db.Adapter, game db.Game, tmpl, stem string, slot int) bool {
	rel, err := adapter.RenderVars(tmpl, adapter.Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: stem, CRC: game.RomCRC32, Slot: slot})
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel)))
	return err == nil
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
			if rel, err := adapter.RenderVars(t, adapter.Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: stem, CRC: game.RomCRC32, Slot: s}); err == nil {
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

// stateLineageFor decides whether a state lineage goes to a device:
//   - the device's app must be able to read the format: if it has written
//     states of the same format family, the newest version it wrote is the
//     newest it is known to read (mGBA reads older versions, not newer);
//   - when several lineages of the same slot would land on the same file,
//     only the most recently updated one the device can read is sent.
func (e *Engine) stateLineageFor(ctx context.Context, device string, key db.SaveKey, active db.ActiveSave) (bool, string) {
	format := db.CoreFormat(key.CoreName)
	if format == "" {
		return true, ""
	}
	family, ver, ok := formats.SplitFormat(format)
	if !ok {
		return true, ""
	}
	readable := func(f string) bool {
		fam, v, ok := formats.SplitFormat(f)
		if !ok {
			return true
		}
		max, seen := e.deviceMaxStateVersion(ctx, device, db.CoreBase(key.CoreName), fam)
		return !seen || v <= max
	}
	if !readable(format) {
		max, _ := e.deviceMaxStateVersion(ctx, device, db.CoreBase(key.CoreName), family)
		return false, fmt.Sprintf("device writes %s v%d; v%d is newer than it can load", family, max, ver)
	}
	all, err := db.ActiveForGame(ctx, e.store.DB, key.GameID)
	if err != nil {
		return true, ""
	}
	for _, o := range all {
		if o.SaveType != key.SaveType || o.Slot != key.Slot || o.CoreName == key.CoreName ||
			db.CoreBase(o.CoreName) != db.CoreBase(key.CoreName) {
			continue
		}
		if o.UpdatedAt > active.UpdatedAt && readable(db.CoreFormat(o.CoreName)) {
			return false, "a newer lineage (" + o.CoreName + ") owns this slot on the device"
		}
	}
	return true, ""
}

// deviceMaxStateVersion is the newest version of a state format family the
// device has itself written for a core.
func (e *Engine) deviceMaxStateVersion(ctx context.Context, device, core, family string) (int, bool) {
	rows, err := e.store.DB.QueryContext(ctx, `SELECT DISTINCT core_name FROM save_revisions
		WHERE source_device_id=? AND save_type='state' AND core_name LIKE ?`, device, core+"@"+family+"-v%")
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	max, seen := 0, false
	for rows.Next() {
		var c string
		if rows.Scan(&c) != nil {
			continue
		}
		if fam, v, ok := formats.SplitFormat(db.CoreFormat(c)); ok && fam == family {
			if !seen || v > max {
				max, seen = v, true
			}
		}
	}
	return max, seen
}
