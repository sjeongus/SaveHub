package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/catalog"
	"savehub/internal/db"
	"savehub/internal/formats"
	"savehub/internal/plugins"
	"savehub/internal/validate"
	"savehub/internal/vault"
)

var errUnknownGame = errors.New("unknown game")

// Outcome describes what ingestion decided for a path (returned for tests/CLI).
type Outcome string

const (
	OutIgnored          Outcome = "ignored"
	OutRemoved          Outcome = "removed"
	OutUnmatched        Outcome = "unmatched"
	OutUnknownGame      Outcome = "unknown_game"
	OutZeroByte         Outcome = "zero_byte"
	OutLoopback         Outcome = "loopback"
	OutInSync           Outcome = "in_sync"
	OutSnapshotOnly     Outcome = "snapshot_only"
	OutConflictCopy     Outcome = "conflict_copy"
	OutDiverged         Outcome = "diverged"
	OutAlreadyDecided   Outcome = "already_decided"
	OutFailedValidation Outcome = "failed_validation"
	OutPromoted         Outcome = "promoted"
	OutNewerElsewhere   Outcome = "newer_copy_elsewhere" // dry run only: another device holds a newer copy
	OutError            Outcome = "error"
)

// ProcessPath ingests one device file (after debounce). Safe to call repeatedly.
func (e *Engine) ProcessPath(ctx context.Context, device, rel string) Outcome {
	e.mu.Lock()
	defer e.mu.Unlock()
	out, err := e.ingest(ctx, device, rel)
	if err != nil {
		e.log.Error("ingest failed", "device", device, "path", rel, "err", err)
		return OutError
	}
	return out
}

func (e *Engine) ingest(ctx context.Context, device, rel string) (Outcome, error) {
	return e.ingestDepth(ctx, device, rel, 0)
}

func (e *Engine) ingestDepth(ctx context.Context, device, rel string, depth int) (Outcome, error) {
	d, m, ok := e.device(device)
	if !ok {
		return OutIgnored, nil
	}
	if adapter.IsIgnored(rel) {
		return OutIgnored, nil
	}
	abs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel))
	st, err := os.Stat(abs)
	if errors.Is(err, os.ErrNotExist) {
		e.remember(device, rel, nil)
		e.log.Debug("file gone; deletions are never propagated", "device", device, "path", rel)
		return OutRemoved, nil
	}
	if err != nil {
		return OutError, err
	}
	if st.IsDir() {
		return OutIgnored, nil
	}

	matches := m.MatchAll(rel)
	if len(matches) == 0 {
		e.recordUnmatched(ctx, db.Unmatched{DeviceID: device, RelPath: rel, Reason: "no_adapter_match"})
		e.remember(device, rel, st)
		return OutUnmatched, nil
	}
	mt := matches[0]
	if mt.Kind == adapter.KindThumb {
		if mt.ConflictCopy {
			e.remember(device, rel, st)
			return OutIgnored, nil // thumbnails are derivative; the state conflict copy is what matters
		}
		srel, err := mt.StateRel()
		if err != nil {
			return OutError, err
		}
		return e.ingestDepth(ctx, device, srel, depth)
	}

	res, err := ResolveMatches(ctx, e.store.DB, matches)
	if err != nil {
		return OutError, err
	}
	if !res.Found && !res.Ambiguous && mt.CRC != "" && !e.cfg.DryRun {
		// Folder keyed by ROM CRC32 that SaveHub has not seen: learn which game
		// it is from a game.txt the frontend keeps beside it, if any.
		if e.learnCRC(ctx, d, rel, mt.CRC, res.Systems) {
			if res, err = ResolveMatches(ctx, e.store.DB, matches); err != nil {
				return OutError, err
			}
		}
	}
	if !res.Found && mt.Stem == "" && mt.CRC != "" {
		mt.Stem = "crc:" + mt.CRC // shown in Unmatched; pick the game there to record its CRC
	}
	if res.Ambiguous {
		e.log.Warn("filename matches a registered game in several systems; not syncing until resolved", "device", device, "path", rel, "systems", res.Systems)
		e.recordUnmatched(ctx, db.Unmatched{DeviceID: device, RelPath: rel, SystemID: strings.Join(res.Systems, ","), Stem: mt.Stem, Reason: "ambiguous_system"})
		e.remember(device, rel, st)
		return OutUnknownGame, nil
	}
	var game db.Game
	if res.Found {
		mt, game = res.Match, res.Game
	} else if len(res.Systems) > 1 {
		// A shared core folder (e.g. Gambatte for gb + gbc): the system cannot be
		// inferred from the path, so the game must be registered first.
		e.recordUnmatched(ctx, db.Unmatched{DeviceID: device, RelPath: rel, SystemID: strings.Join(res.Systems, ","), Stem: mt.Stem, Reason: "unknown_game"})
		e.remember(device, rel, st)
		return OutUnknownGame, nil
	} else {
		game, err = e.resolveGame(ctx, mt)
		if errors.Is(err, errUnknownGame) {
			e.recordUnmatched(ctx, db.Unmatched{DeviceID: device, RelPath: rel, SystemID: mt.Adapter.SystemID, Stem: mt.Stem, Reason: "unknown_game"})
			e.remember(device, rel, st)
			return OutUnknownGame, nil
		}
		if err != nil {
			return OutError, err
		}
	}

	data, err := os.ReadFile(abs)
	if err != nil {
		return OutError, err
	}
	if len(data) == 0 {
		e.log.Warn("rejected zero-byte file", "device", device, "path", rel)
		e.recordUnmatched(ctx, db.Unmatched{DeviceID: device, RelPath: rel, SystemID: mt.Adapter.SystemID, Stem: mt.Stem, Reason: "zero_byte"})
		e.remember(device, rel, st)
		return OutZeroByte, nil
	}
	if !e.cfg.DryRun {
		db.ClearUnmatched(ctx, e.store.DB, device, rel)
	}

	key := db.SaveKey{GameID: game.ID, SaveType: mt.SaveType(), CoreName: mt.CoreName(), Slot: mt.Slot}
	if key.SaveType == db.SaveBattery {
		key.Slot = db.SlotBattery
	}

	canonical, err := e.toCanonical(mt.Adapter, convType(key), data)
	if err != nil {
		return OutError, fmt.Errorf("converter %s: %w", mt.Adapter.ConverterID, err)
	}
	fileSHA, sha := vault.HashBytes(data), vault.HashBytes(canonical)
	if key.SaveType == db.SaveState {
		// Each recognised state format is its own lineage in the vault.
		key.CoreName = db.WithFormat(key.CoreName, formats.StateFormat(canonical))
	}

	ps, psKnown, err := db.GetPathState(ctx, e.store.DB, device, rel)
	if err != nil {
		return OutError, err
	}

	// Loop prevention: this path still holds exactly what we last wrote there or
	// ingested from there.
	if !mt.ConflictCopy && psKnown && fileSHA == ps.FileSHA256 {
		if key.SaveType == db.SaveState {
			e.attachThumbnailIfMissing(ctx, d, mt, game, key, sha)
		}
		if !e.cfg.DryRun {
			e.rememberStem(ctx, device, game.ID, mt.Stem)
		}
		e.remember(device, rel, st)
		return OutLoopback, nil
	}

	active, err := db.GetActive(ctx, e.store.DB, key)
	hasActive := err == nil
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return OutError, err
	}

	vkind := validate.Battery
	if key.SaveType == db.SaveState {
		vkind = validate.State
	}
	verr := validate.Bytes(canonical, vkind)

	subs, err := db.ListSubscriptions(ctx, e.store.DB, device)
	if err != nil {
		return OutError, err
	}
	pol := db.EffectivePolicy(subs, device, game)
	subscribed := (key.SaveType == db.SaveBattery && pol.Battery) || (key.SaveType == db.SaveState && pol.States)

	openConf, err := db.OpenConflictsForKey(ctx, e.store.DB, key)
	if err != nil {
		return OutError, err
	}

	// ---- decide ----
	var out Outcome
	switch {
	case verr != nil:
		out = OutFailedValidation
	case hasActive && sha == active.ActiveSHA256 && !mt.ConflictCopy:
		out = OutInSync
	case !subscribed:
		out = OutSnapshotOnly
	case mt.ConflictCopy:
		out = OutConflictCopy
	case len(openConf) > 0:
		out = OutDiverged // key is paused; every new divergent edit is queued for review
	case hasActive && (!psKnown || ps.CanonicalSHA256 != active.ActiveSHA256) &&
		!(psKnown && e.isCurrentInSiblingLineage(ctx, key, ps.CanonicalSHA256)):
		// The path's last known content is not the active revision (it was edited
		// from an older base), or SaveHub has never seen this path before and it
		// differs from the active save. Either way: review, never overwrite.
		out = OutDiverged
	default:
		out = OutPromoted
	}

	// Adoption of a save nobody has promoted yet (typically the first run after
	// migrating from an existing Syncthing setup): if another subscribed device
	// holds a different, newer copy of this same save, ingest that one first.
	// The newest copy becomes active; this (older) one then diverges and is
	// queued for review instead of being pushed over the newer one.
	if out == OutPromoted && !hasActive && depth < 8 {
		if nd, nrel, ok := e.newerCandidate(ctx, game, key, device, rel, st.ModTime(), sha); ok {
			if e.cfg.DryRun {
				// Nothing is applied in a dry run, so following the chain would
				// just repeat; report the decision instead.
				e.log.Info("ingest", "device", device, "path", rel, "game", game.ID, "type", key.SaveType,
					"core", key.CoreName, "slot", key.Slot, "sha", short(sha), "outcome", OutNewerElsewhere,
					"newer_device", nd, "newer_path", nrel, "dry_run", true)
				return OutNewerElsewhere, nil
			}
			e.log.Info("newer copy of an unadopted save exists on another device; ingesting it first",
				"device", device, "path", rel, "newer_device", nd, "newer_path", nrel)
			if _, err := e.ingestDepth(ctx, nd, nrel, depth+1); err != nil {
				return OutError, err
			}
			return e.ingestDepth(ctx, device, rel, depth+1)
		}
	}
	if out == OutDiverged || out == OutConflictCopy || out == OutFailedValidation {
		reason := map[Outcome]string{OutDiverged: db.ReasonDiverged, OutConflictCopy: db.ReasonSyncthingConflict, OutFailedValidation: db.ReasonFailedValidation}[out]
		if prev, err := db.FindConflict(ctx, e.store.DB, key, device, sha, reason); err == nil && prev.Status != db.StatusOpen {
			out = OutAlreadyDecided // the user already ruled on exactly this content
		}
	}

	e.log.Info("ingest", "device", device, "path", rel, "game", game.ID, "type", key.SaveType,
		"core", key.CoreName, "slot", key.Slot, "sha", short(sha), "outcome", out, "dry_run", e.cfg.DryRun)
	if e.cfg.DryRun {
		return out, nil
	}

	// ---- apply: every revision is snapshotted before anything else ----
	meta := map[string]any{"source_path": rel, "source_core": mt.Adapter.CoreName}
	if verr != nil {
		meta["validation_error"] = verr.Error()
	}
	rev, err := e.snapshot(ctx, d, mt.Adapter, game, key, data, canonical, st.ModTime().Unix(), meta)
	if err != nil {
		return OutError, err
	}
	if key.SaveType == db.SaveState && !mt.ConflictCopy {
		e.attachThumbnailIfMissing(ctx, d, mt, game, key, rev.SHA256)
	}
	e.rememberStem(ctx, device, game.ID, mt.Stem)

	expected := ""
	if hasActive {
		expected = active.ActiveSHA256
	}

	switch out {
	case OutInSync:
		err = e.markPath(ctx, device, rel, key, fileSHA, sha)
	case OutSnapshotOnly:
		// nothing beyond the snapshot
	case OutAlreadyDecided:
		if mt.ConflictCopy {
			// Settled before and in history now, so nothing is waiting on this copy.
			if err := os.Remove(abs); err != nil {
				e.log.Warn("remove settled conflict copy", "device", device, "path", rel, "err", err)
			} else {
				e.remember(device, rel, nil)
				return out, nil
			}
		}
	case OutFailedValidation:
		err = e.openConflict(ctx, key, device, sha, expected, db.ReasonFailedValidation, rel, false)
	case OutConflictCopy:
		err = e.openConflict(ctx, key, device, sha, expected, db.ReasonSyncthingConflict, rel, false)
		e.q.add(device, mt.OriginalRel) // make sure the other side of the conflict is snapshotted too
	case OutDiverged:
		err = e.openConflict(ctx, key, device, sha, expected, db.ReasonDiverged, rel, true)
	case OutPromoted:
		err = e.store.InTx(ctx, func(tx *sql.Tx) error {
			if err := db.SetActive(ctx, tx, key, sha); err != nil {
				return err
			}
			return e.markPathTx(ctx, tx, device, rel, key, fileSHA, sha)
		})
		if err == nil {
			e.materialize(game, key, rev, canonical)
			err = e.reconcile(ctx, key, "")
		}
	}
	if err != nil {
		return OutError, err
	}
	e.remember(device, rel, st)
	return out, nil
}

// rememberStem records the ROM filename a device uses for a game (ignored for
// paths keyed by CRC, which carry no filename).
func (e *Engine) rememberStem(ctx context.Context, device, gameID, stem string) {
	if stem != "" && !strings.HasPrefix(stem, "crc:") {
		db.SetDeviceStem(ctx, e.store.DB, device, gameID, stem)
	}
}

// learnCRC reads a game.txt next to a CRC-keyed path (Pokedaisy keeps one in
// each per-game states folder) and, if its first line names exactly one
// registered game among the candidate systems, records the CRC on that game.
func (e *Engine) learnCRC(ctx context.Context, d db.Device, rel, crc string, systems []string) bool {
	dir := path.Dir(rel)
	for dir != "." && dir != "/" {
		b, err := os.ReadFile(filepath.Join(e.DeviceRoot(d), filepath.FromSlash(dir), "game.txt"))
		if err == nil {
			name := ""
			for _, line := range strings.Split(string(b), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					name = line
					break
				}
			}
			name = catalog.StripROMExt(path.Base(strings.ReplaceAll(name, "\\", "/")))
			var hits []db.Game
			for _, s := range systems {
				if g, err := db.ResolveStem(ctx, e.store.DB, s, name); err == nil {
					hits = append(hits, g)
				}
			}
			if len(hits) == 0 {
				// game.txt holds a display title ("Pokémon Unbound"), not the ROM
				// filename: compare by catalog.GameKey (accents, tags, case folded).
				key := catalog.GameKey(name)
				if games, err := db.ListGames(ctx, e.store.DB); err == nil && key != "" {
					for _, g := range games {
						if !containsStr(systems, g.SystemID) {
							continue
						}
						stems, _ := db.StemsForGame(ctx, e.store.DB, g)
						for _, st := range stems {
							if catalog.GameKey(st) == key {
								hits = append(hits, g)
								break
							}
						}
					}
				}
			}
			if len(hits) == 1 && hits[0].RomCRC32 == "" {
				if err := db.SetGameCRC(ctx, e.store.DB, hits[0].ID, crc); err == nil {
					e.log.Info("learned ROM CRC32 from game.txt", "game", hits[0].ID, "crc32", crc)
					return true
				}
			}
			return false
		}
		dir = path.Dir(dir)
	}
	return false
}

// markPath records that rel on device holds the given revision (per-path and
// per-device sync state).
func (e *Engine) markPath(ctx context.Context, device, rel string, key db.SaveKey, fileSHA, canon string) error {
	return e.markPathTx(ctx, e.store.DB, device, rel, key, fileSHA, canon)
}

func (e *Engine) markPathTx(ctx context.Context, q db.DBTX, device, rel string, key db.SaveKey, fileSHA, canon string) error {
	if err := db.SetPathState(ctx, q, device, rel, key, fileSHA, canon); err != nil {
		return err
	}
	return db.SetSyncState(ctx, q, device, key, canon, fileSHA)
}

// openConflict inserts a conflict row, or (supersede=true) replaces the incoming
// sha of this device's existing open conflict on the same key.
func (e *Engine) openConflict(ctx context.Context, key db.SaveKey, device, incoming, expected, reason, rel string, supersede bool) error {
	if prev, err := db.FindConflict(ctx, e.store.DB, key, device, incoming, reason); err == nil && prev.Status == db.StatusOpen {
		return nil // idempotent
	}
	if supersede {
		open, err := db.OpenConflictsForKey(ctx, e.store.DB, key)
		if err != nil {
			return err
		}
		for _, c := range open {
			if c.DeviceID == device && c.Reason == reason {
				e.log.Warn("conflict superseded by newer divergent edit", "conflict", c.ID, "device", device, "sha", short(incoming))
				return db.SupersedeConflict(ctx, e.store.DB, c.ID, incoming, rel)
			}
		}
	}
	id, err := db.InsertConflict(ctx, e.store.DB, db.Conflict{SaveKey: key, DeviceID: device, IncomingSHA256: incoming,
		ExpectedSHA256: expected, Reason: reason, IncomingPath: rel})
	if err == nil {
		e.log.Warn("conflict opened; outbound pushes for this save are paused", "conflict", id, "key", key.String(), "device", device, "reason", reason)
	}
	return err
}

// snapshot writes canonical bytes (and raw device bytes when a converter changed
// them) into history and records the revision. Idempotent.
func (e *Engine) snapshot(ctx context.Context, d db.Device, a db.Adapter, game db.Game, key db.SaveKey, raw, canonical []byte, mtime int64, meta map[string]any) (db.Revision, error) {
	sha := vault.HashBytes(canonical)
	if existing, err := db.GetRevision(ctx, e.store.DB, key, sha); err == nil && e.vault.Exists(existing.StoragePath, "") {
		return existing, nil
	}
	var storage string
	if key.SaveType == db.SaveBattery {
		if part := key.PartOf(); part != "" {
			tmpl, _ := adapter.TemplateFor(a, key)
			storage = vault.PartPath(game.SystemID, gameDir(game.ID), part, sha, adapter.PartExt(tmpl))
		} else {
			storage = vault.BatteryPath(game.SystemID, gameDir(game.ID), sha, a.BatteryExt)
		}
	} else {
		storage = vault.StatePath(game.SystemID, gameDir(game.ID), key.CoreName, key.Slot, sha, ".state")
	}
	if err := e.vault.Put(storage, canonical); err != nil {
		return db.Revision{}, err
	}
	if meta == nil {
		meta = map[string]any{}
	}
	if fileSHA := vault.HashBytes(raw); fileSHA != sha {
		rp := vault.RawPath(game.SystemID, gameDir(game.ID), fileSHA, a.BatteryExt)
		if err := e.vault.Put(rp, raw); err != nil {
			return db.Revision{}, err
		}
		meta["raw_sha256"], meta["raw_path"] = fileSHA, rp
	}
	if parsed := plugins.ParseAll(canonical, game.SystemID, convType(key)); len(parsed) > 0 {
		meta["parsed"] = parsed
	}
	mj, _ := json.Marshal(meta)
	rev := db.Revision{SHA256: sha, GameID: game.ID, SaveType: key.SaveType, CoreName: key.CoreName,
		Slot: key.Slot, ByteSize: int64(len(canonical)), SourceDeviceID: d.ID, SourceMtime: mtime,
		IngestedAt: db.Now(), StoragePath: storage, MetadataJSON: string(mj)}
	if key.SaveType == db.SaveState {
		rev.CoreVersion = a.CoreVersion
	}
	if _, err := db.InsertRevision(ctx, e.store.DB, rev); err != nil {
		return db.Revision{}, err
	}
	return db.GetRevision(ctx, e.store.DB, key, sha)
}

// attachThumbnailIfMissing pairs a state's sibling screenshot with its revision.
func (e *Engine) attachThumbnailIfMissing(ctx context.Context, d db.Device, mt adapter.Match, game db.Game, key db.SaveKey, sha string) {
	if e.cfg.DryRun || mt.Adapter.StateThumbTemplate == "" {
		return
	}
	rev, err := db.GetRevision(ctx, e.store.DB, key, sha)
	if err != nil || rev.ThumbnailPath != "" {
		return
	}
	trel, err := mt.Render(mt.Adapter.StateThumbTemplate)
	if err != nil {
		return
	}
	img, err := os.ReadFile(filepath.Join(e.DeviceRoot(d), filepath.FromSlash(trel)))
	if err != nil {
		return
	}
	if err := validate.Bytes(img, validate.Thumbnail); err != nil {
		e.log.Warn("ignoring invalid thumbnail", "device", d.ID, "path", trel, "err", err)
		return
	}
	tp := vault.ThumbPath(game.SystemID, gameDir(game.ID), vault.HashBytes(img))
	if err := e.vault.Put(tp, img); err != nil {
		e.log.Error("store thumbnail", "err", err)
		return
	}
	db.SetRevisionThumbnail(ctx, e.store.DB, key, sha, tp)
	e.rememberPath(d.ID, trel)
}

// convType is the SaveType passed to converters and parsers: "battery",
// "state", or "part:<name>" for companion files (converters should pass
// unknown types through unchanged).
func convType(k db.SaveKey) string {
	if p := k.PartOf(); p != "" {
		return db.PartPrefix + p
	}
	return k.SaveType
}

func (e *Engine) toCanonical(a db.Adapter, saveType string, data []byte) ([]byte, error) {
	if saveType == db.SaveBattery {
		// Known container formats (RetroArch RZIP SaveRAM, DeSmuME .dsv footer)
		// are unwrapped to the raw save. The original bytes stay in history.
		if raw, kind, err := formats.Normalize(data); err == nil && kind != formats.Raw {
			data = raw
		} else if err != nil {
			e.log.Warn("could not unwrap save container; keeping it as is", "err", err)
		}
	}
	conv, err := plugins.Converter(a.ConverterID)
	if err != nil || conv == nil {
		return data, err
	}
	return conv.ToCanonical(data, plugins.ConvertRequest{SystemID: a.SystemID, SaveType: saveType, Core: a.CoreName, Ext: a.BatteryExt})
}

// fromCanonical encodes canonical bytes for a target. existing is the
// target's current content (nil when absent).
func (e *Engine) fromCanonical(a db.Adapter, saveType string, data, existing []byte) ([]byte, error) {
	conv, err := plugins.Converter(a.ConverterID)
	if err != nil {
		return nil, err
	}
	if conv != nil {
		if data, err = conv.FromCanonical(data, plugins.ConvertRequest{SystemID: a.SystemID, SaveType: saveType, Core: a.CoreName, Ext: a.BatteryExt}); err != nil {
			return nil, err
		}
	}
	if saveType == db.SaveBattery {
		return formats.Encode(data, a.BatteryExt, existing)
	}
	return data, nil
}

func (e *Engine) resolveGame(ctx context.Context, mt adapter.Match) (db.Game, error) {
	g, err := db.ResolveStem(ctx, e.store.DB, mt.Adapter.SystemID, mt.Stem)
	if err == nil {
		return g, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return g, err
	}
	if !e.cfg.AutoCreateGames {
		return g, errUnknownGame
	}
	id, err := NewGameID(ctx, e.store.DB, mt.Adapter.SystemID, mt.Stem)
	if err != nil {
		return g, err
	}
	g = db.Game{ID: id, SystemID: mt.Adapter.SystemID, CanonicalStem: mt.Stem}
	if e.cfg.DryRun {
		return g, nil
	}
	if err := db.InsertGame(ctx, e.store.DB, g); err != nil {
		return g, err
	}
	e.log.Info("auto-created game", "game", id, "stem", mt.Stem)
	return g, nil
}

func (e *Engine) recordUnmatched(ctx context.Context, u db.Unmatched) {
	e.log.Debug("unmatched path", "device", u.DeviceID, "path", u.RelPath, "reason", u.Reason)
	if e.cfg.DryRun {
		return
	}
	if err := db.RecordUnmatched(ctx, e.store.DB, u); err != nil {
		e.log.Error("record unmatched", "err", err)
	}
	if fn := e.onUnmatched.Load(); fn != nil && (u.Reason == "no_adapter_match" || u.Reason == "unknown_game") {
		(*fn)(u.DeviceID)
	}
}

// materialize mirrors the active revision into DATA_DIR/vault for browsing/backup.
func (e *Engine) materialize(game db.Game, key db.SaveKey, rev db.Revision, canonical []byte) {
	if e.cfg.DryRun {
		return
	}
	var rel string
	if key.SaveType == db.SaveBattery {
		name := game.CanonicalStem
		if part := key.PartOf(); part != "" {
			name += "." + part
		}
		rel = path.Join(game.SystemID, name+path.Ext(rev.StoragePath))
	} else {
		slot, _ := adapter.Render("{slot}", "", "", "x", key.Slot)
		rel = path.Join(game.SystemID, "states", key.CoreName, game.CanonicalStem+".state"+slot)
	}
	dst, err := vault.SafeJoin(e.cfg.VaultDir(), rel)
	if err == nil {
		err = vault.AtomicWrite(dst, canonical)
	}
	if err != nil {
		e.log.Warn("materialize vault view", "err", err)
	}
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// newerCandidate looks on every subscribed device (including other core folders
// of the same device) for a copy of key
// (rendered with each known stem of the game) whose content differs from sha
// and whose mtime is strictly newer than mtime. Returns the newest one.
func (e *Engine) newerCandidate(ctx context.Context, game db.Game, key db.SaveKey, self, selfRel string, mtime time.Time, sha string) (string, string, bool) {
	adapters, err := db.AdaptersForSystem(ctx, e.store.DB, game.SystemID)
	if err != nil {
		return "", "", false
	}
	subs, err := db.ListSubscriptions(ctx, e.store.DB, "")
	if err != nil {
		return "", "", false
	}
	stems, err := db.StemsForGame(ctx, e.store.DB, game)
	if err != nil {
		return "", "", false
	}
	var bestDev, bestRel string
	best := mtime
	for _, a := range adapters {
		d, _, ok := e.device(a.DeviceID)
		if !ok {
			continue
		}
		pol := db.EffectivePolicy(subs, d.ID, game)
		tmpl, ok := adapter.TemplateFor(a, key)
		if !ok {
			continue
		}
		if key.SaveType == db.SaveState {
			if !pol.States || a.CoreName != db.CoreBase(key.CoreName) {
				continue
			}
		} else if !pol.Battery {
			continue
		}
		cands := stems
		if ds, _ := db.DeviceStem(ctx, e.store.DB, d.ID, game.ID); ds != "" {
			cands = append([]string{ds}, stems...)
		}
		for _, stem := range cands {
			rel, err := adapter.RenderVars(tmpl, adapter.Vars{Ext: a.BatteryExt, Core: a.CoreName, Stem: stem, CRC: game.RomCRC32, Slot: key.Slot})
			if err != nil || (d.ID == self && rel == selfRel) {
				continue
			}
			abs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel))
			st, err := os.Stat(abs)
			if err != nil || st.Size() == 0 || !st.ModTime().After(best) {
				continue
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				continue
			}
			canon, err := e.toCanonical(a, convType(key), data)
			if err != nil || vault.HashBytes(canon) == sha || validate.Bytes(canon, kindOf(key)) != nil {
				continue
			}
			if key.SaveType == db.SaveState && db.WithFormat(a.CoreName, formats.StateFormat(canon)) != key.CoreName {
				continue // a different state format is a different lineage
			}
			if ps, ok, _ := db.GetPathState(ctx, e.store.DB, d.ID, rel); ok && ps.CanonicalSHA256 == vault.HashBytes(canon) {
				continue // already known to the hub
			}
			best, bestDev, bestRel = st.ModTime(), d.ID, rel
		}
	}
	return bestDev, bestRel, bestDev != ""
}

func kindOf(k db.SaveKey) validate.Kind {
	if k.SaveType == db.SaveState {
		return validate.State
	}
	return validate.Battery
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// isCurrentInSiblingLineage reports whether sha is the current revision of
// another format lineage of the same state slot (the device loaded that
// state and saved in its own format: a normal continuation, not a conflict).
func (e *Engine) isCurrentInSiblingLineage(ctx context.Context, key db.SaveKey, sha string) bool {
	if key.SaveType != db.SaveState || sha == "" {
		return false
	}
	all, err := db.ActiveForGame(ctx, e.store.DB, key.GameID)
	if err != nil {
		return false
	}
	for _, o := range all {
		if o.SaveType == key.SaveType && o.Slot == key.Slot && o.CoreName != key.CoreName &&
			db.CoreBase(o.CoreName) == db.CoreBase(key.CoreName) && o.ActiveSHA256 == sha {
			return true
		}
	}
	return false
}
