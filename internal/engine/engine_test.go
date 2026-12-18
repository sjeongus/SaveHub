package engine

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"savehub/internal/adapter"
	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/vault"
)

type harness struct {
	t   *testing.T
	e   *Engine
	ctx context.Context
	dir string
}

var pngBytes = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}, []byte("IHDR....rest")...)

// newHarness sets up three devices:
//
//	deck  – RetroArch, mgba (gba)
//	miyoo – OnionOS, gpsp  (gba)
//	muos  – muOS, mgba     (gba)
//
// all subscribed to gba battery + states.
func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		DBPath:          filepath.Join(dir, "config", "savehub.db"),
		DataDir:         filepath.Join(dir, "data"),
		DevicesDir:      filepath.Join(dir, "devices"),
		AutoCreateGames: true,
	}
	store, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := context.Background()
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	e := New(cfg, store, nil, log)
	h := &harness{t: t, e: e, ctx: ctx, dir: dir}

	add := func(id, preset, core, coreDir string) {
		must(t, db.UpsertDevice(ctx, store.DB, db.Device{ID: id, DisplayName: id, RootPath: id}))
		a, err := adapter.FromPreset(preset, id, "gba", core, coreDir, ".srm")
		must(t, err)
		_, err = db.UpsertAdapter(ctx, store.DB, a)
		must(t, err)
		must(t, db.SetSubscription(ctx, store.DB, db.Subscription{DeviceID: id, SystemID: "gba", SyncBattery: true, SyncStates: true, Mode: "include"}))
		must(t, os.MkdirAll(filepath.Join(cfg.DevicesDir, id), 0o755))
	}
	add("deck", "retroarch", "mgba", "mGBA")
	add("miyoo", "onion", "gpsp", "gpSP")
	add("muos", "muos", "mgba", "mGBA")
	must(t, e.Reload(ctx))
	return h
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (h *harness) path(device, rel string) string {
	return filepath.Join(h.e.cfg.DevicesDir, device, filepath.FromSlash(rel))
}

func (h *harness) write(device, rel string, data []byte) {
	h.t.Helper()
	p := h.path(device, rel)
	must(h.t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(h.t, os.WriteFile(p, data, 0o644))
}

func (h *harness) read(device, rel string) []byte {
	h.t.Helper()
	b, err := os.ReadFile(h.path(device, rel))
	if err != nil {
		h.t.Fatalf("read %s/%s: %v", device, rel, err)
	}
	return b
}

func (h *harness) exists(device, rel string) bool {
	_, err := os.Stat(h.path(device, rel))
	return err == nil
}

func (h *harness) ingest(device, rel string, want Outcome) {
	h.t.Helper()
	if got := h.e.ProcessPath(h.ctx, device, rel); got != want {
		h.t.Fatalf("ingest %s/%s: got %s, want %s", device, rel, got, want)
	}
}

func (h *harness) openConflicts() []db.Conflict {
	cs, err := db.ListConflicts(h.ctx, h.e.store.DB, db.StatusOpen)
	must(h.t, err)
	return cs
}

const (
	deckSave  = "saves/mGBA/Pokemon Unbound.srm"
	miyooSave = "Saves/CurrentProfile/saves/gpSP/Pokemon Unbound.srm"
	muosSave  = "MUOS/save/file/mGBA/Pokemon Unbound.srm"
)

func TestPromoteFanOutAndLoopPrevention(t *testing.T) {
	h := newHarness(t)
	v1 := []byte("save-v1")
	h.write("deck", deckSave, v1)
	h.ingest("deck", deckSave, OutPromoted)

	if !bytes.Equal(h.read("miyoo", miyooSave), v1) || !bytes.Equal(h.read("muos", muosSave), v1) {
		t.Fatal("fan-out did not deliver v1 to all subscribed devices")
	}
	// Our own pushes come back through the watcher: must be ignored.
	h.ingest("miyoo", miyooSave, OutLoopback)
	h.ingest("muos", muosSave, OutLoopback)
	// Re-scan of the source is idempotent.
	h.ingest("deck", deckSave, OutLoopback)

	// Snapshot exists in history.
	rev, err := db.GetRevision(h.ctx, h.e.store.DB, db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}, vault.HashBytes(v1))
	must(t, err)
	if !h.e.vault.Exists(rev.StoragePath, rev.SHA256) {
		t.Fatal("history snapshot missing")
	}

	// Miyoo plays on and saves v2 (based on v1): promoted, pushed to the others.
	v2 := []byte("save-v2")
	h.write("miyoo", miyooSave, v2)
	h.ingest("miyoo", miyooSave, OutPromoted)
	if !bytes.Equal(h.read("deck", deckSave), v2) || !bytes.Equal(h.read("muos", muosSave), v2) {
		t.Fatal("v2 not fanned out")
	}
	if n := len(h.openConflicts()); n != 0 {
		t.Fatalf("unexpected conflicts: %d", n)
	}
}

func TestDivergedOfflineKeepActive(t *testing.T) {
	h := newHarness(t)
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	// muos receives v1. Deck then saves v2 and it's promoted.
	h.write("deck", deckSave, []byte("v2-deck"))
	h.ingest("deck", deckSave, OutPromoted)
	// Meanwhile muos (offline, still on v1 base) saved its own v2. Simulate
	// Syncthing delivering muos' edit after we pushed v2-deck: overwrite file.
	h.write("muos", muosSave, []byte("v2-muos"))
	// Device state says muos last got v2-deck… but to model "edited an older base"
	// we must look at it from the hub: muos' last_synced is v2-deck, and its
	// file differs → this is a normal edit based on v2-deck. To model true
	// divergence, roll muos' sync state back to v1 (it never received v2-deck).
	must(t, db.SetSyncState(h.ctx, h.e.store.DB, "muos", db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}, vault.HashBytes([]byte("v1")), ""))
	h.ingest("muos", muosSave, OutDiverged)

	cs := h.openConflicts()
	if len(cs) != 1 || cs[0].Reason != db.ReasonDiverged || cs[0].DeviceID != "muos" {
		t.Fatalf("want one diverged conflict for muos, got %+v", cs)
	}
	// While open, further edits from deck are not promoted / pushed.
	h.write("deck", deckSave, []byte("v3-deck"))
	h.ingest("deck", deckSave, OutDiverged)
	if !bytes.Equal(h.read("miyoo", miyooSave), []byte("v2-deck")) {
		t.Fatal("push should be paused while conflict open")
	}

	// Resolve both: keep active for muos, keep incoming for deck's v3.
	cs = h.openConflicts()
	if len(cs) != 2 {
		t.Fatalf("want 2 open conflicts, got %d", len(cs))
	}
	for _, c := range cs {
		action := ActionKeepActive
		if c.DeviceID == "deck" {
			action = ActionKeepIncoming
		}
		if _, err := h.e.ResolveConflict(h.ctx, c.ID, action); err != nil {
			t.Fatal(err)
		}
	}
	for _, dev := range [][2]string{{"deck", deckSave}, {"miyoo", miyooSave}, {"muos", muosSave}} {
		if got := h.read(dev[0], dev[1]); !bytes.Equal(got, []byte("v3-deck")) {
			t.Fatalf("%s has %q after resolution, want v3-deck", dev[0], got)
		}
	}
	// muos' divergent save is preserved in history.
	if _, err := db.GetRevision(h.ctx, h.e.store.DB, db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}, vault.HashBytes([]byte("v2-muos"))); err != nil {
		t.Fatal("divergent revision not in history:", err)
	}
}

func TestNewDeviceWithExistingSaveConflicts(t *testing.T) {
	h := newHarness(t)
	h.write("deck", deckSave, []byte("deck-save"))
	h.write("miyoo", miyooSave, []byte("miyoo-save"))
	h.ingest("deck", deckSave, OutPromoted) // push to miyoo must NOT clobber its unknown file
	if !bytes.Equal(h.read("miyoo", miyooSave), []byte("miyoo-save")) {
		t.Fatal("un-ingested device file was overwritten")
	}
	h.ingest("miyoo", miyooSave, OutDiverged)
	c := h.openConflicts()[0]
	res, err := h.e.ResolveConflict(h.ctx, c.ID, ActionBranch)
	must(t, err)
	if res.BranchGame == "" {
		t.Fatal("branch game not created")
	}
	if !bytes.Equal(h.read("miyoo", miyooSave), []byte("deck-save")) {
		t.Fatal("miyoo should be returned to the active save after branching")
	}
	a, err := db.GetActive(h.ctx, h.e.store.DB, db.SaveKey{GameID: res.BranchGame, SaveType: "battery", Slot: -1})
	must(t, err)
	if a.ActiveSHA256 != vault.HashBytes([]byte("miyoo-save")) {
		t.Fatal("branch active sha mismatch")
	}
}

func TestSyncthingConflictCopy(t *testing.T) {
	h := newHarness(t)
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	cc := "saves/mGBA/Pokemon Unbound.sync-conflict-20261201-101500-ABCDEF1.srm"
	h.write("deck", cc, []byte("other-side"))
	h.ingest("deck", cc, OutConflictCopy)
	h.ingest("deck", cc, OutConflictCopy) // idempotent
	cs := h.openConflicts()
	if len(cs) != 1 || cs[0].Reason != db.ReasonSyncthingConflict {
		t.Fatalf("got %+v", cs)
	}
	_, err := h.e.ResolveConflict(h.ctx, cs[0].ID, ActionKeepIncoming)
	must(t, err)
	if h.exists("deck", cc) {
		t.Fatal("conflict copy should be removed after resolution")
	}
	for _, dev := range [][2]string{{"deck", deckSave}, {"miyoo", miyooSave}, {"muos", muosSave}} {
		if got := h.read(dev[0], dev[1]); !bytes.Equal(got, []byte("other-side")) {
			t.Fatalf("%s has %q, want other-side", dev[0], got)
		}
	}
	// The losing side is still in history.
	if _, err := db.GetRevision(h.ctx, h.e.store.DB, db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}, vault.HashBytes([]byte("v1"))); err != nil {
		t.Fatal(err)
	}
}

func TestStateIsolationAndThumbnail(t *testing.T) {
	h := newHarness(t)
	state := "states/mGBA/Pokemon Unbound.state2"
	thumb := state + ".png"
	h.write("deck", thumb, pngBytes)
	h.write("deck", state, []byte("RASTATE-data"))
	h.ingest("deck", state, OutPromoted)

	// muos has the same core (mgba) → gets state + thumbnail; miyoo runs gpsp → nothing.
	if !bytes.Equal(h.read("muos", "MUOS/save/state/mGBA/Pokemon Unbound.state2"), []byte("RASTATE-data")) {
		t.Fatal("state not pushed to same-core device")
	}
	if !bytes.Equal(h.read("muos", "MUOS/save/state/mGBA/Pokemon Unbound.state2.png"), pngBytes) {
		t.Fatal("thumbnail not pushed")
	}
	if h.exists("miyoo", "Saves/CurrentProfile/states/gpSP/Pokemon Unbound.state2") {
		t.Fatal("state leaked to a different core")
	}
	rev, err := db.GetRevision(h.ctx, h.e.store.DB, db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "state", CoreName: "mgba", Slot: 2}, vault.HashBytes([]byte("RASTATE-data")))
	must(t, err)
	if rev.ThumbnailPath == "" {
		t.Fatal("thumbnail not paired")
	}
	// Thumbnail events fold onto the state path.
	h.e.Enqueue("deck", thumb)
	if items := h.e.q.all(); len(items) != 1 || items[0].rel != state {
		t.Fatalf("thumb not folded onto state: %+v", items)
	}
}

func TestValidationAndZeroByte(t *testing.T) {
	h := newHarness(t)
	h.write("deck", deckSave, nil)
	h.ingest("deck", deckSave, OutZeroByte)

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(bytes.Repeat([]byte("state"), 100))
	zw.Close()
	corrupt := gz.Bytes()
	corrupt = append([]byte{}, corrupt[:len(corrupt)-6]...) // truncate trailer
	state := "states/mGBA/Pokemon Unbound.state"
	h.write("deck", state, corrupt)
	h.ingest("deck", state, OutFailedValidation)
	cs := h.openConflicts()
	if len(cs) != 1 || cs[0].Reason != db.ReasonFailedValidation {
		t.Fatalf("got %+v", cs)
	}
	if h.exists("muos", "MUOS/save/state/mGBA/Pokemon Unbound.state") {
		t.Fatal("invalid state was pushed")
	}
	if _, err := h.e.ResolveConflict(h.ctx, cs[0].ID, ActionKeepIncoming); err == nil {
		t.Fatal("promoting a failed-validation revision must be refused")
	}
}

func TestRollbackAndUnsubscribe(t *testing.T) {
	h := newHarness(t)
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	h.write("deck", deckSave, []byte("v2"))
	h.ingest("deck", deckSave, OutPromoted)

	key := db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}
	must(t, h.e.Rollback(h.ctx, key, vault.HashBytes([]byte("v1"))))
	for _, dev := range [][2]string{{"deck", deckSave}, {"miyoo", miyooSave}, {"muos", muosSave}} {
		if got := h.read(dev[0], dev[1]); !bytes.Equal(got, []byte("v1")) {
			t.Fatalf("%s has %q after rollback", dev[0], got)
		}
	}

	// Unsubscribe miyoo from the game with file deletion.
	must(t, h.e.SetSubscription(h.ctx, db.Subscription{DeviceID: "miyoo", GameID: "gba/pokemon_unbound", Mode: "exclude"}, true))
	if h.exists("miyoo", miyooSave) {
		t.Fatal("unsubscribed save should be deleted")
	}
	// Further deck saves no longer reach miyoo.
	h.write("deck", deckSave, []byte("v3"))
	h.ingest("deck", deckSave, OutPromoted)
	if h.exists("miyoo", miyooSave) {
		t.Fatal("excluded device received a push")
	}
	// An excluded device's own file is snapshotted but never promoted.
	h.write("miyoo", miyooSave, []byte("rogue"))
	h.ingest("miyoo", miyooSave, OutSnapshotOnly)
	if !bytes.Equal(h.read("deck", deckSave), []byte("v3")) {
		t.Fatal("excluded device's save leaked")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	h := newHarness(t)
	h.e.cfg.DryRun = true
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	if h.exists("miyoo", miyooSave) {
		t.Fatal("dry run pushed a file")
	}
	if _, err := os.Stat(h.e.cfg.HistoryDir()); err == nil {
		t.Fatal("dry run wrote history")
	}
	if as, _ := db.ActiveForGame(h.ctx, h.e.store.DB, ""); len(as) != 0 {
		t.Fatal("dry run changed active_saves")
	}
}

func TestUnknownGameWithoutAutoCreate(t *testing.T) {
	h := newHarness(t)
	h.e.cfg.AutoCreateGames = false
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutUnknownGame)
	um, _ := db.ListUnmatched(h.ctx, h.e.store.DB)
	if len(um) != 1 || um[0].Stem != "Pokemon Unbound" {
		t.Fatalf("unmatched not recorded: %+v", um)
	}
	// Register the game under a different canonical name + alias → resolves.
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: "gba/unbound", SystemID: "gba", CanonicalStem: "Unbound"}))
	must(t, db.AddAlias(h.ctx, h.e.store.DB, "gba", "Pokemon Unbound", "gba/unbound"))
	h.ingest("deck", deckSave, OutPromoted)
	// The device's own stem is used when pushing back; others fall back to canonical.
	if !h.exists("miyoo", "Saves/CurrentProfile/saves/gpSP/Unbound.srm") {
		t.Fatal("expected canonical stem on device without known stem")
	}
}
