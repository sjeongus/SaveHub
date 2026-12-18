package engine

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		must(t, db.UpsertDevice(ctx, store.DB, db.Device{ID: id, DisplayName: id, RootPath: id, Folders: []db.DeviceFolder{{FolderID: "fld-" + id}}}))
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

func (h *harness) age(device, rel string, d time.Duration) {
	h.t.Helper()
	t := time.Now().Add(-d)
	must(h.t, os.Chtimes(h.path(device, rel), t, t))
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
	k := db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}
	must(t, db.SetPathState(h.ctx, h.e.store.DB, "muos", muosSave, k, vault.HashBytes([]byte("v1")), vault.HashBytes([]byte("v1"))))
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
	h.age("miyoo", miyooSave, 2*time.Hour)  // deck's copy is the newest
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

// Migrating from an existing setup: two devices hold different copies of a save
// nobody has adopted yet. Whatever order the files are seen in, the newest copy
// wins, devices without a copy get it, and the older copy becomes a conflict.
// Nothing is overwritten.
func TestAdoptionPrefersNewestCopy(t *testing.T) {
	for _, first := range []string{"deck", "miyoo"} {
		t.Run("first="+first, func(t *testing.T) {
			h := newHarness(t)
			h.write("deck", deckSave, []byte("deck-old"))
			h.write("miyoo", miyooSave, []byte("miyoo-new"))
			h.age("deck", deckSave, 48*time.Hour)
			if first == "deck" {
				h.e.ProcessPath(h.ctx, "deck", deckSave)
				h.e.ProcessPath(h.ctx, "miyoo", miyooSave)
			} else {
				h.e.ProcessPath(h.ctx, "miyoo", miyooSave)
				h.e.ProcessPath(h.ctx, "deck", deckSave)
			}
			a, err := db.GetActive(h.ctx, h.e.store.DB, db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1})
			must(t, err)
			if a.ActiveSHA256 != vault.HashBytes([]byte("miyoo-new")) {
				t.Fatal("newest copy should be active")
			}
			if !bytes.Equal(h.read("deck", deckSave), []byte("deck-old")) {
				t.Fatal("older copy must not be overwritten before review")
			}
			if !bytes.Equal(h.read("muos", muosSave), []byte("miyoo-new")) {
				t.Fatal("device without a copy should receive the newest")
			}
			cs := h.openConflicts()
			if len(cs) != 1 || cs[0].DeviceID != "deck" {
				t.Fatalf("want one conflict for deck, got %+v", cs)
			}
		})
	}
}

// Pushes are held back while a device's Syncthing folder is not in sync, and
// delivered once it is.
func TestPushDeferredUntilFolderReady(t *testing.T) {
	h := newHarness(t)
	ready := false
	h.e.Ready = func(_ context.Context, d db.Device, _ string) (bool, string) {
		if d.ID == "miyoo" && !ready {
			return false, "initial sync in progress"
		}
		return true, ""
	}
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	if h.exists("miyoo", miyooSave) {
		t.Fatal("pushed into a folder that is not ready")
	}
	if _, waiting := h.e.Deferred()["miyoo"]; !waiting {
		t.Fatal("miyoo should be listed as deferred")
	}
	if !h.exists("muos", muosSave) {
		t.Fatal("ready devices should still receive the push")
	}
	ready = true
	h.e.InvalidateReady("miyoo")
	must(t, h.e.ReconcileAll(h.ctx))
	if !bytes.Equal(h.read("miyoo", miyooSave), []byte("v1")) {
		t.Fatal("deferred push not delivered once ready")
	}
	if len(h.e.Deferred()) != 0 {
		t.Fatal("deferred list should be empty")
	}
}

func TestOverlappingDeviceFoldersAreExcluded(t *testing.T) {
	h := newHarness(t)
	must(t, db.UpsertDevice(h.ctx, h.e.store.DB, db.Device{ID: "old_shared", DisplayName: "x", RootPath: "deck"}))
	must(t, h.e.Reload(h.ctx))
	dis := h.e.Disabled()
	if _, ok := dis["deck"]; !ok {
		t.Fatalf("deck should be disabled, got %v", dis)
	}
	if _, ok := dis["old_shared"]; !ok {
		t.Fatalf("old_shared should be disabled, got %v", dis)
	}
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutIgnored)
}

func TestAliasStemAndEmptyPlaceholder(t *testing.T) {
	h := newHarness(t)
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: "gba/emerald", SystemID: "gba", CanonicalStem: "Pokemon - Emerald Version (USA, Europe)"}))
	must(t, db.AddAlias(h.ctx, h.e.store.DB, "gba", "Pokemon Emerald", "gba/emerald"))
	deck := "saves/mGBA/Pokemon - Emerald Version (USA, Europe).srm"
	miyooAlias := "Saves/CurrentProfile/saves/gpSP/Pokemon Emerald.srm"
	muosEmpty := "MUOS/save/file/mGBA/Pokemon - Emerald Version (USA, Europe).srm"
	h.write("deck", deck, []byte("emerald-v2"))
	h.write("miyoo", miyooAlias, []byte("emerald-v1"))
	h.age("miyoo", miyooAlias, time.Hour)
	h.write("muos", muosEmpty, nil)
	h.ingest("deck", deck, OutPromoted)
	if h.exists("miyoo", "Saves/CurrentProfile/saves/gpSP/Pokemon - Emerald Version (USA, Europe).srm") {
		t.Fatal("push created a duplicate under the canonical name instead of using the device's alias")
	}
	if !bytes.Equal(h.read("miyoo", miyooAlias), []byte("emerald-v1")) {
		t.Fatal("un-ingested alias file must not be overwritten")
	}
	if !bytes.Equal(h.read("muos", muosEmpty), []byte("emerald-v2")) {
		t.Fatal("empty placeholder should be replaced")
	}
}

// One device with two cores for the same system holding different saves for
// one game (e.g. "Beetle PSX" and "Beetle PSX HW" folders) must settle into a
// single conflict, not ping-pong promotions between the two files. A third
// core folder without a save for the game receives nothing.
func TestMultiCoreSameDeviceSettles(t *testing.T) {
	h := newHarness(t)
	for _, a := range []db.Adapter{
		{DeviceID: "deck", SystemID: "gba", CoreName: "gpsp", BatteryTemplate: "saves/gpSP/{stem}{ext}", BatteryExt: ".srm"},
		{DeviceID: "deck", SystemID: "gba", CoreName: "vba", BatteryTemplate: "saves/VBA/{stem}{ext}", BatteryExt: ".sav"},
	} {
		_, err := db.UpsertAdapter(h.ctx, h.e.store.DB, a)
		must(t, err)
	}
	must(t, h.e.Reload(h.ctx))
	h.write("deck", deckSave, []byte("mgba-copy"))
	h.write("deck", "saves/gpSP/Pokemon Unbound.srm", []byte("gpsp-copy"))
	h.age("deck", "saves/gpSP/Pokemon Unbound.srm", time.Hour)
	h.e.RescanDevice("deck", true)
	for i := 0; i < 4; i++ {
		h.e.Drain(h.ctx)
		h.e.RescanDevice("deck", true)
	}
	res := h.e.Drain(h.ctx)
	for _, r := range res {
		if r.Outcome == OutPromoted {
			t.Fatalf("still promoting after settling: %+v", r)
		}
	}
	if !bytes.Equal(h.read("deck", deckSave), []byte("mgba-copy")) || !bytes.Equal(h.read("deck", "saves/gpSP/Pokemon Unbound.srm"), []byte("gpsp-copy")) {
		t.Fatal("neither copy may be overwritten before review")
	}
	if cs := h.openConflicts(); len(cs) != 1 || cs[0].IncomingPath != "saves/gpSP/Pokemon Unbound.srm" {
		t.Fatalf("want one conflict for the older gpSP copy, got %d: %+v", len(cs), cs)
	}
	if h.exists("deck", "saves/VBA/Pokemon Unbound.sav") {
		t.Fatal("core folder without a save for this game should not get a copy")
	}
	// Resolving keep-active brings the gpSP copy in line and it stays settled.
	_, err := h.e.ResolveConflict(h.ctx, h.openConflicts()[0].ID, ActionKeepActive)
	must(t, err)
	if !bytes.Equal(h.read("deck", "saves/gpSP/Pokemon Unbound.srm"), []byte("mgba-copy")) {
		t.Fatal("keep active should update the other core folder")
	}
	h.e.RescanDevice("deck", true)
	for _, r := range h.e.Drain(h.ctx) {
		if r.Outcome != OutLoopback && r.Outcome != OutInSync {
			t.Fatalf("not settled after resolution: %+v", r)
		}
	}
}

// A device whose saves and states are separate Syncthing folders: readiness is
// checked per folder, and Syncthing events map back through the sub-path.
func TestSplitSavesAndStatesFolders(t *testing.T) {
	h := newHarness(t)
	must(t, db.UpsertDevice(h.ctx, h.e.store.DB, db.Device{ID: "muos", DisplayName: "muos", RootPath: "muos", Folders: []db.DeviceFolder{
		{FolderID: "muos-saves", SubPath: "MUOS/save/file"}, {FolderID: "muos-states", SubPath: "MUOS/save/state"}}}))
	must(t, h.e.Reload(h.ctx))
	if dev, sub, ok := h.e.DeviceForFolder("muos-states"); !ok || dev != "muos" || sub != "MUOS/save/state" {
		t.Fatalf("folder mapping: %v %v %v", dev, sub, ok)
	}
	statesReady := false
	h.e.Ready = func(_ context.Context, d db.Device, folder string) (bool, string) {
		if folder == "muos-states" && !statesReady {
			return false, "still syncing"
		}
		return true, ""
	}
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	state := "states/mGBA/Pokemon Unbound.state1"
	h.write("deck", state, []byte("state-v1"))
	h.ingest("deck", state, OutPromoted)
	if !bytes.Equal(h.read("muos", muosSave), []byte("v1")) {
		t.Fatal("battery push into the ready saves folder should happen")
	}
	muosState := "MUOS/save/state/mGBA/Pokemon Unbound.state1"
	if h.exists("muos", muosState) {
		t.Fatal("state push into a not-ready states folder must wait")
	}
	if why := h.e.Deferred()["muos"]; !strings.Contains(why, "muos-states") {
		t.Fatalf("deferral should name the folder, got %q", why)
	}
	statesReady = true
	h.e.InvalidateReady("muos")
	must(t, h.e.ReconcileAll(h.ctx))
	if !bytes.Equal(h.read("muos", muosState), []byte("state-v1")) {
		t.Fatal("state not delivered once its folder is ready")
	}

	// A path outside every registered folder is never written.
	must(t, db.UpsertDevice(h.ctx, h.e.store.DB, db.Device{ID: "muos", DisplayName: "muos", RootPath: "muos", Folders: []db.DeviceFolder{
		{FolderID: "muos-saves", SubPath: "MUOS/save/file"}}}))
	must(t, h.e.Reload(h.ctx))
	if ok, why := h.e.ready(h.ctx, db.Device{ID: "muos"}, muosState); ok || !strings.Contains(why, "not inside") {
		t.Fatalf("expected refusal for a path outside folders, got %v %q", ok, why)
	}
}

// Companion files (here a Gambatte RTC file) travel with the battery save as
// independent parts: pushed alongside it, updated on their own, and only to
// adapters that define that companion.
func TestCompanionFiles(t *testing.T) {
	h := newHarness(t)
	for _, a := range []db.Adapter{
		{DeviceID: "deck", SystemID: "gbc", CoreName: "gambatte", BatteryExt: ".srm", BatteryTemplate: "saves/Gambatte/{stem}{ext}", Companions: "rtc=saves/Gambatte/{stem}.rtc"},
		{DeviceID: "miyoo", SystemID: "gbc", CoreName: "gambatte", BatteryExt: ".srm", BatteryTemplate: "Saves/CurrentProfile/saves/Gambatte/{stem}{ext}", Companions: "rtc=Saves/CurrentProfile/saves/Gambatte/{stem}.rtc"},
		{DeviceID: "muos", SystemID: "gbc", CoreName: "gearboy", BatteryExt: ".srm", BatteryTemplate: "MUOS/save/file/Gearboy/{stem}{ext}"},
	} {
		_, err := db.UpsertAdapter(h.ctx, h.e.store.DB, a)
		must(t, err)
		must(t, db.SetSubscription(h.ctx, h.e.store.DB, db.Subscription{DeviceID: a.DeviceID, SystemID: "gbc", SyncBattery: true, Mode: "include"}))
	}
	must(t, h.e.Reload(h.ctx))
	srm, rtc := "saves/Gambatte/Pokemon Crystal Clear.srm", "saves/Gambatte/Pokemon Crystal Clear.rtc"
	h.write("deck", srm, []byte("crystal-sram"))
	h.write("deck", rtc, []byte("rtc-1"))
	h.ingest("deck", srm, OutPromoted)
	h.ingest("deck", rtc, OutPromoted)

	if !bytes.Equal(h.read("miyoo", "Saves/CurrentProfile/saves/Gambatte/Pokemon Crystal Clear.rtc"), []byte("rtc-1")) {
		t.Fatal("companion not pushed with the save")
	}
	if !bytes.Equal(h.read("muos", "MUOS/save/file/Gearboy/Pokemon Crystal Clear.srm"), []byte("crystal-sram")) {
		t.Fatal("main save should reach the core without the companion")
	}
	if h.exists("muos", "MUOS/save/file/Gearboy/Pokemon Crystal Clear.rtc") {
		t.Fatal("companion pushed to an adapter that does not define it")
	}
	// The RTC changes on its own (the clock ticks); only it is re-synced.
	h.write("deck", rtc, []byte("rtc-2"))
	h.ingest("deck", rtc, OutPromoted)
	if !bytes.Equal(h.read("miyoo", "Saves/CurrentProfile/saves/Gambatte/Pokemon Crystal Clear.rtc"), []byte("rtc-2")) {
		t.Fatal("updated companion not pushed")
	}
	// Both parts are versioned separately in history.
	revs, err := db.RevisionsForGame(h.ctx, h.e.store.DB, "gbc/pokemon_crystal_clear")
	must(t, err)
	parts := map[string]int{}
	for _, r := range revs {
		parts[r.CoreName]++
		if r.CoreName == "part:rtc" && !strings.Contains(r.StoragePath, "/parts/rtc/") {
			t.Fatalf("companion stored at %s", r.StoragePath)
		}
	}
	if parts[""] != 1 || parts["part:rtc"] != 2 {
		t.Fatalf("revisions per part: %v", parts)
	}
}

// SaveHub's view is per system. One core folder may serve several systems
// (Gambatte: gb + gbc); each file's system comes from the game registry, and
// pushes land in whichever folder the target device uses for that system.
func TestSharedCoreFolderRoutesBySystem(t *testing.T) {
	h := newHarness(t)
	ads := []db.Adapter{
		{DeviceID: "deck", SystemID: "gb", CoreName: "gambatte", BatteryExt: ".srm", BatteryTemplate: "saves/Gambatte/{stem}{ext}"},
		{DeviceID: "deck", SystemID: "gbc", CoreName: "gambatte", BatteryExt: ".srm", BatteryTemplate: "saves/Gambatte/{stem}{ext}"},
		{DeviceID: "muos", SystemID: "gb", CoreName: "gearboy", BatteryExt: ".srm", BatteryTemplate: "MUOS/save/file/Gearboy/{stem}{ext}"},
		{DeviceID: "muos", SystemID: "gbc", CoreName: "sameboy", BatteryExt: ".srm", BatteryTemplate: "MUOS/save/file/SameBoy/{stem}{ext}"},
	}
	for _, a := range ads {
		_, err := db.UpsertAdapter(h.ctx, h.e.store.DB, a)
		must(t, err)
	}
	for _, dev := range []string{"deck", "muos"} {
		for _, sys := range []string{"gb", "gbc"} {
			must(t, db.SetSubscription(h.ctx, h.e.store.DB, db.Subscription{DeviceID: dev, SystemID: sys, SyncBattery: true, Mode: "include"}))
		}
	}
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: "gb/pokemon_red", SystemID: "gb", CanonicalStem: "Pokemon Red"}))
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: "gbc/pokemon_crystal", SystemID: "gbc", CanonicalStem: "Pokemon Crystal"}))
	must(t, h.e.Reload(h.ctx))

	h.write("deck", "saves/Gambatte/Pokemon Red.srm", []byte("red"))
	h.write("deck", "saves/Gambatte/Pokemon Crystal.srm", []byte("crystal"))
	h.ingest("deck", "saves/Gambatte/Pokemon Red.srm", OutPromoted)
	h.ingest("deck", "saves/Gambatte/Pokemon Crystal.srm", OutPromoted)
	if !bytes.Equal(h.read("muos", "MUOS/save/file/Gearboy/Pokemon Red.srm"), []byte("red")) {
		t.Fatal("gb game should land in the device's gb folder (Gearboy)")
	}
	if !bytes.Equal(h.read("muos", "MUOS/save/file/SameBoy/Pokemon Crystal.srm"), []byte("crystal")) {
		t.Fatal("gbc game should land in the device's gbc folder (SameBoy)")
	}
	if h.exists("muos", "MUOS/save/file/SameBoy/Pokemon Red.srm") || h.exists("muos", "MUOS/save/file/Gearboy/Pokemon Crystal.srm") {
		t.Fatal("save landed in the other system's folder")
	}

	// Unknown name in a shared folder: never guessed, even with auto-create on.
	h.write("deck", "saves/Gambatte/Mystery Hack.srm", []byte("x"))
	h.ingest("deck", "saves/Gambatte/Mystery Hack.srm", OutUnknownGame)
	um, _ := db.ListUnmatched(h.ctx, h.e.store.DB)
	found := false
	for _, u := range um {
		if u.Stem == "Mystery Hack" && u.SystemID == "gb,gbc" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unmatched entry listing gb,gbc: %+v", um)
	}
	// Same name registered in both systems: flagged, not synced.
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: "gb/tetris", SystemID: "gb", CanonicalStem: "Tetris"}))
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: "gbc/tetris", SystemID: "gbc", CanonicalStem: "Tetris"}))
	h.write("deck", "saves/Gambatte/Tetris.srm", []byte("t"))
	h.ingest("deck", "saves/Gambatte/Tetris.srm", OutUnknownGame)
}

// The Ayn Thor runs RetroArch and Pokedaisy ("app profiles": one device, two
// apps, each in its own folders). GBA saves on the Thor should go to
// Pokedaisy. Play there, sync back, continue on the RG35XXH (muOS / RetroArch
// mGBA), and back again. Pokedaisy states only travel between Pokedaisy apps.
func TestPokedaisyHandoff(t *testing.T) {
	h := newHarness(t)
	ctx, q := h.ctx, h.e.store.DB
	must(t, db.UpsertDevice(ctx, q, db.Device{ID: "thor", DisplayName: "AYN Thor", RootPath: "thor", Folders: []db.DeviceFolder{
		{FolderID: "thor-ra-saves", SubPath: "retroarch/saves"}, {FolderID: "thor-ra-states", SubPath: "retroarch/states"},
		{FolderID: "thor-pd-saves", SubPath: "pokedaisy/saves"}, {FolderID: "thor-pd-states", SubPath: "pokedaisy/states"}}}))
	for _, a := range []db.Adapter{
		{DeviceID: "thor", SystemID: "gba", CoreName: "mgba", BatteryExt: ".srm", Priority: 50,
			BatteryTemplate: "retroarch/saves/mGBA/{stem}{ext}", StateTemplate: "retroarch/states/mGBA/{stem}.state{slot}"},
		{DeviceID: "thor", SystemID: "gba", CoreName: "pokedaisy", BatteryExt: ".sav", Priority: 1,
			BatteryTemplate: "pokedaisy/saves/{stem}{ext}", StateTemplate: "pokedaisy/states/{crc32}/{pdslot}",
			StateThumbTemplate: "pokedaisy/states/{crc32}/{pdslot}.png"},
	} {
		_, err := db.UpsertAdapter(ctx, q, a)
		must(t, err)
	}
	must(t, db.SetSubscription(ctx, q, db.Subscription{DeviceID: "thor", SystemID: "gba", SyncBattery: true, SyncStates: true, Mode: "include", PreferCore: "pokedaisy"}))
	must(t, db.InsertGame(ctx, q, db.Game{ID: "gba/pokemon_emerald", SystemID: "gba", CanonicalStem: "Pokemon Emerald"}))
	must(t, h.e.Reload(ctx))

	rg := "MUOS/save/file/mGBA/Pokemon Emerald.srm"
	pd := "pokedaisy/saves/Pokemon Emerald.sav"
	// 1. Existing save on the RG35XXH reaches Pokedaisy on the Thor (as .sav),
	//    not RetroArch's mGBA folder (which has more saves, but is not preferred).
	h.write("muos", rg, []byte("emerald-gym3"))
	h.ingest("muos", rg, OutPromoted)
	if !bytes.Equal(h.read("thor", pd), []byte("emerald-gym3")) {
		t.Fatal("save not placed where Pokedaisy expects it")
	}
	if h.exists("thor", "retroarch/saves/mGBA/Pokemon Emerald.srm") {
		t.Fatal("save should go to the preferred app only")
	}
	// 2. Play on the Thor: Pokedaisy writes a new .sav, a dated backup and a state.
	h.write("thor", pd, []byte("emerald-gym5"))
	h.write("thor", "pokedaisy/saves/pokedaisy-backups/Pokemon Emerald.backup-20261218-101500.sav", []byte("emerald-gym3"))
	h.write("thor", "pokedaisy/states/1f1c08fb/game.txt", []byte("Pokemon Emerald.gba\n"))
	h.write("thor", "pokedaisy/states/1f1c08fb/ss1", []byte("pd-state-slot1"))
	h.write("thor", "pokedaisy/states/1f1c08fb/ss1.png", pngBytes)
	h.e.RescanDevice("thor", true)
	h.e.Drain(ctx)
	// 3. Pick up on the RG35XXH exactly where we left off.
	if !bytes.Equal(h.read("muos", rg), []byte("emerald-gym5")) {
		t.Fatal("RG35XXH did not receive the save played on the Thor")
	}
	g, _ := db.GetGame(ctx, q, "gba/pokemon_emerald")
	if g.RomCRC32 != "1F1C08FB" {
		t.Fatalf("CRC not learned from game.txt: %q", g.RomCRC32)
	}
	a, err := db.GetActive(ctx, q, db.SaveKey{GameID: "gba/pokemon_emerald", SaveType: "state", CoreName: "pokedaisy", Slot: 1})
	must(t, err)
	if a.ActiveSHA256 != vault.HashBytes([]byte("pd-state-slot1")) {
		t.Fatal("Pokedaisy state not versioned")
	}
	if h.exists("muos", "MUOS/save/state/mGBA/Pokemon Emerald.state1") {
		t.Fatal("Pokedaisy state must not be pushed to RetroArch mGBA")
	}
	um, _ := db.ListUnmatched(ctx, q)
	for _, u := range um {
		if strings.Contains(u.RelPath, "pokedaisy-backups") {
			t.Fatalf("backups must be ignored, got %+v", u)
		}
	}
	// 4. Continue on the RG35XXH, then back to the Thor.
	h.write("muos", rg, []byte("emerald-elite4"))
	h.ingest("muos", rg, OutPromoted)
	if !bytes.Equal(h.read("thor", pd), []byte("emerald-elite4")) {
		t.Fatal("Thor did not receive the RG35XXH progress")
	}
	if n := len(h.openConflicts()); n != 0 {
		t.Fatalf("unexpected conflicts: %d", n)
	}
}

func TestPreferCoreCopiesIntoPokedaisyWhenMGBAExists(t *testing.T) {
	h := newHarness(t)
	ctx, q := h.ctx, h.e.store.DB
	must(t, db.UpsertDevice(ctx, q, db.Device{ID: "thor", DisplayName: "AYN Thor", RootPath: "thor", Folders: []db.DeviceFolder{
		{FolderID: "thor-saves", SubPath: "saves"},
		{FolderID: "thor-states", SubPath: "states"},
		{FolderID: "thor-pd", SubPath: "pokedaisy"},
	}}))
	for _, a := range []db.Adapter{
		{DeviceID: "thor", SystemID: "gba", CoreName: "mgba", BatteryExt: ".srm", Priority: 1000,
			BatteryTemplate: "saves/mGBA/{stem}{ext}", StateTemplate: "states/mGBA/{stem}.state{slot}"},
		{DeviceID: "thor", SystemID: "gba", CoreName: "pokedaisy", BatteryExt: ".sav", Priority: 900,
			BatteryTemplate: "pokedaisy/saves/{stem}{ext}", StateTemplate: "pokedaisy/states/{crc32}/{pdslot}",
			StateThumbTemplate: "pokedaisy/states/{crc32}/{pdslot}.png"},
	} {
		_, err := db.UpsertAdapter(ctx, q, a)
		must(t, err)
	}
	must(t, db.InsertGame(ctx, q, db.Game{ID: "gba/pokemon_unbound", SystemID: "gba", CanonicalStem: "Pokemon Unbound"}))
	must(t, db.SetSubscription(ctx, q, db.Subscription{DeviceID: "thor", SystemID: "gba", SyncBattery: true, SyncStates: true, Mode: "include"}))
	must(t, h.e.Reload(ctx))

	mgbaRel := "saves/mGBA/Pokemon Unbound.srm"
	pdRel := "pokedaisy/saves/Pokemon Unbound.sav"
	muosRel := "MUOS/save/file/mGBA/Pokemon Unbound.srm"

	// 1. Thor already has an mGBA save (e.g. synced from the old shared folder).
	h.write("thor", mgbaRel, []byte("unbound-badge1"))
	h.ingest("thor", mgbaRel, OutPromoted)

	// 2. User picks "Play in Pokedaisy" for Pokemon Unbound and applies changes.
	must(t, h.e.ApplySubscriptions(ctx, []SubChange{{
		Sub: db.Subscription{
			DeviceID:    "thor",
			GameID:      "gba/pokemon_unbound",
			SyncBattery: true,
			SyncStates:  true,
			Mode:        "include",
			PreferCore:  "pokedaisy",
		},
	}}))

	if !bytes.Equal(h.read("thor", pdRel), []byte("unbound-badge1")) {
		t.Fatal("expected existing save to be copied into pokedaisy/saves/ when Play in Pokedaisy is chosen")
	}

	// 3. Play in Pokedaisy and update its .sav: it syncs cleanly to muOS and keeps mGBA in sync too.
	h.write("thor", pdRel, []byte("unbound-badge2"))
	h.ingest("thor", pdRel, OutPromoted)
	if !bytes.Equal(h.read("muos", muosRel), []byte("unbound-badge2")) {
		t.Fatal("muos did not receive updated save from Pokedaisy")
	}
	if !bytes.Equal(h.read("thor", mgbaRel), []byte("unbound-badge2")) {
		t.Fatal("mGBA on Thor did not receive updated save from Pokedaisy")
	}
	if n := len(h.openConflicts()); n != 0 {
		t.Fatalf("unexpected conflicts: %d", n)
	}
}

func mgbaState(version byte, tag string) []byte {
	return append([]byte{version, 0, 0, 0x01}, []byte(tag)...)
}

// Two devices write different mGBA state formats into the same slot: they get
// separate vault lineages (no conflict), and the device whose app only writes
// v7 is never sent the v11 state.
func TestStateFormatLineagesAreIsolated(t *testing.T) {
	h := newHarness(t)
	deckState := "states/mGBA/Pokemon Unbound.state1"
	muosState := "MUOS/save/state/mGBA/Pokemon Unbound.state1"
	h.write("muos", muosState, mgbaState(7, "muos-old-core"))
	h.ingest("muos", muosState, OutPromoted) // v7 lineage, also pushed to the deck (no state there yet)
	h.write("deck", deckState, mgbaState(11, "deck-new-core"))
	h.ingest("deck", deckState, OutPromoted) // v11 is its own lineage: promoted, not a conflict

	if n := len(h.openConflicts()); n != 0 {
		t.Fatalf("incompatible formats must not conflict, got %d", n)
	}
	if got := h.read("muos", muosState); !bytes.Equal(got, mgbaState(7, "muos-old-core")) {
		t.Fatal("v11 state was sent to a device that only writes v7")
	}
	for _, core := range []string{"mgba@mgba-gba-v7", "mgba@mgba-gba-v11"} {
		if _, err := db.GetActive(h.ctx, h.e.store.DB, db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "state", CoreName: core, Slot: 1}); err != nil {
			t.Fatalf("lineage %s missing: %v", core, err)
		}
	}
	// Newer progress in the older format flows up: the deck's mGBA (v11) can
	// load v7, so it receives the muOS device's newest state (the deck's own v11
	// state stays in history)...
	h.write("muos", muosState, mgbaState(7, "muos-progress"))
	h.ingest("muos", muosState, OutPromoted)
	if got := h.read("deck", deckState); !bytes.Equal(got, mgbaState(7, "muos-progress")) {
		t.Fatalf("deck should get the newest readable progress, has %q", got)
	}
	// ...but never down: new v11 progress on the deck does not reach muOS.
	h.write("deck", deckState, mgbaState(11, "deck-later"))
	h.ingest("deck", deckState, OutPromoted)
	if got := h.read("muos", muosState); !bytes.Equal(got, mgbaState(7, "muos-progress")) {
		t.Fatal("v11 progress reached a device that can only load v7")
	}
	if n := len(h.openConflicts()); n != 0 {
		t.Fatalf("no conflicts expected, got %d", n)
	}
}

func TestBackfillStateLineages(t *testing.T) {
	h := newHarness(t)
	k := db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "state", CoreName: "mgba", Slot: 2}
	must(t, db.InsertGame(h.ctx, h.e.store.DB, db.Game{ID: k.GameID, SystemID: "gba", CanonicalStem: "Pokemon Unbound"}))
	data := mgbaState(11, "legacy")
	sha := vault.HashBytes(data)
	sp := vault.StatePath("gba", "pokemon_unbound", "mgba", 2, sha, ".state")
	must(t, h.e.vault.Put(sp, data))
	_, err := db.InsertRevision(h.ctx, h.e.store.DB, db.Revision{SHA256: sha, GameID: k.GameID, SaveType: "state", CoreName: "mgba", Slot: 2,
		ByteSize: int64(len(data)), SourceMtime: 1, IngestedAt: 1, StoragePath: sp})
	must(t, err)
	must(t, db.SetActive(h.ctx, h.e.store.DB, k, sha))
	n, err := h.e.BackfillStateLineages(h.ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("moved %d", n)
	}
	if _, err := db.GetActive(h.ctx, h.e.store.DB, db.SaveKey{GameID: k.GameID, SaveType: "state", CoreName: "mgba@mgba-gba-v11", Slot: 2}); err != nil {
		t.Fatal("active not moved to lineage")
	}
	if n, _ := h.e.BackfillStateLineages(h.ctx); n != 0 {
		t.Fatal("backfill not idempotent")
	}
}

func TestCleanupUnsynced(t *testing.T) {
	h := newHarness(t)
	h.write("deck", deckSave, []byte("v1"))
	h.ingest("deck", deckSave, OutPromoted)
	// Exclude without deleting: the miyoo keeps a file it no longer syncs.
	must(t, h.e.SetSubscription(h.ctx, db.Subscription{DeviceID: "miyoo", GameID: "gba/pokemon_unbound", Mode: "exclude"}, false))
	h.write("miyoo", miyooSave, []byte("local-only"))

	items, err := h.e.CleanupPreview(h.ctx, "miyoo")
	must(t, err)
	if len(items) != 1 || items[0].InHistory {
		t.Fatalf("preview = %+v, want one file not yet in history", items)
	}
	if got, _ := h.e.CleanupPreview(h.ctx, "deck"); len(got) != 0 {
		t.Fatalf("synced device has cleanup candidates: %+v", got)
	}
	res, err := h.e.CleanupUnsynced(h.ctx, "miyoo", nil)
	must(t, err)
	if len(res.Removed) != 1 || h.exists("miyoo", miyooSave) {
		t.Fatalf("cleanup result %+v", res)
	}
	// The deleted content is in history.
	key := db.SaveKey{GameID: "gba/pokemon_unbound", SaveType: "battery", Slot: -1}
	if _, err := db.GetRevision(h.ctx, h.e.store.DB, key, vault.HashBytes([]byte("local-only"))); err != nil {
		t.Fatalf("cleaned file not in history: %v", err)
	}
	if !bytes.Equal(h.read("deck", deckSave), []byte("v1")) {
		t.Fatal("cleanup touched a synced device")
	}
}
