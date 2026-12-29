package companion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"savehub/internal/db"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
	"savehub/internal/vault"
)

func openTestStore(t *testing.T) *db.Store {
	t.Helper()
	s, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewCodeAndPairFlow(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	if _, _, err := NewCode(ctx, store.DB, "missing"); err == nil {
		t.Fatal("expected error for unknown device")
	}

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "ayn_thor",
		DisplayName: "AYN Thor",
		RootPath:    "ayn_thor",
		Folders:     []db.DeviceFolder{{FolderID: "fld-thor"}},
	}); err != nil {
		t.Fatal(err)
	}

	code1, _, err := NewCode(ctx, store.DB, "ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	if len(code1) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code1)
	}
	code2, _, err := NewCode(ctx, store.DB, "ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM companion_codes WHERE device_id='ayn_thor'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected previous code replaced, count=%d", count)
	}

	// Expired code should fail with ErrInvalidCode.
	if _, err := store.DB.ExecContext(ctx, `UPDATE companion_codes SET expires_at=? WHERE code=?`, time.Now().Add(-time.Minute).Unix(), code2); err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, nil, PairRequest{Code: code2}); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode for expired code, got %v", err)
	}

	// Fresh code with surrounding whitespace succeeds, auto-sets OS to android, and cannot be replayed.
	code3, _, err := NewCode(ctx, store.DB, "ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Pair(ctx, store, nil, PairRequest{
		Code:          "  " + code3 + " \n",
		SyncthingID:   "PHONE11-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG",
		Model:         "AYN Thor",
		OSVersion:     "15",
		InstalledApps: []string{"com.retroarch.aarch64", "com.pokedaisy.app"},
	})
	if err != nil {
		t.Fatalf("Pair failed: %v", err)
	}
	if res.Token == "" || res.DeviceID != "ayn_thor" || res.DeviceName != "AYN Thor" {
		t.Fatalf("unexpected PairResult: %+v", res)
	}

	d, err := db.GetDevice(ctx, store.DB, "ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	if d.OS != "android" {
		t.Fatalf("expected OS auto-set to android, got %q", d.OS)
	}

	// slot says it is Linux.
	if err := db.UpsertDevice(ctx, store.DB, db.Device{ID: "rg35xxh", DisplayName: "RG35XXH", RootPath: "rg35xxh"}); err != nil {
		t.Fatal(err)
	}
	slotCode, _, err := NewCode(ctx, store.DB, "rg35xxh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, nil, PairRequest{Code: slotCode, OS: "linux", OSVersion: "BaseOS", SyncMode: "direct"}); err != nil {
		t.Fatal(err)
	}
	if d, err := db.GetDevice(ctx, store.DB, "rg35xxh"); err != nil || d.OS != "slot" {
		t.Fatalf("expected slot, got %q (%v)", d.OS, err)
	}

	// It also corrects a device marked as something else.
	if err := db.SetDeviceOS(ctx, store.DB, "rg35xxh", "muos"); err != nil {
		t.Fatal(err)
	}
	if slotCode, _, err = NewCode(ctx, store.DB, "rg35xxh"); err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, nil, PairRequest{Code: slotCode, OS: "linux"}); err != nil {
		t.Fatal(err)
	}
	if d, err := db.GetDevice(ctx, store.DB, "rg35xxh"); err != nil || d.OS != "slot" {
		t.Fatalf("expected muos corrected to slot, got %q (%v)", d.OS, err)
	}

	// Replay of the redeemed code must return ErrInvalidCode.
	if _, err := Pair(ctx, store, nil, PairRequest{Code: code3}); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode on replay, got %v", err)
	}

	// Authenticate checks valid & invalid tokens and updates last_seen.
	devID, err := Authenticate(ctx, store.DB, res.Token)
	if err != nil || devID != "ayn_thor" {
		t.Fatalf("Authenticate failed: dev=%q err=%v", devID, err)
	}
	if _, err := Authenticate(ctx, store.DB, "wrong-token"); err == nil {
		t.Fatal("expected error for wrong token")
	}

	// Existing OS is preserved when re-pairing.
	if err := db.SetDeviceOS(ctx, store.DB, "ayn_thor", "linux"); err != nil {
		t.Fatal(err)
	}
	code4, _, err := NewCode(ctx, store.DB, "ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, nil, PairRequest{Code: code4}); err != nil {
		t.Fatal(err)
	}
	d, _ = db.GetDevice(ctx, store.DB, "ayn_thor")
	if d.OS != "linux" {
		t.Fatalf("expected existing OS 'linux' preserved, got %q", d.OS)
	}
}

func TestPairPeerVerificationWithSyncthing(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	hubID := "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
	peerID := "THOR111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
	otherID := "OTHR111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/system/status":
			json.NewEncoder(w).Encode(map[string]string{"myID": hubID})
		case "/rest/config/folders/fld-thor":
			json.NewEncoder(w).Encode(map[string]any{
				"id":      "fld-thor",
				"label":   "Thor Saves",
				"devices": []map[string]string{{"deviceID": hubID}, {"deviceID": peerID}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	st := syncthing.New(srv.URL, "test-key")

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "thor",
		DisplayName: "AYN Thor",
		RootPath:    "thor",
		Folders:     []db.DeviceFolder{{FolderID: "fld-thor"}},
	}); err != nil {
		t.Fatal(err)
	}

	code, _, err := NewCode(ctx, store.DB, "thor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, st, PairRequest{Code: code, SyncthingID: otherID}); err == nil || !strings.Contains(err.Error(), "not the device") {
		t.Fatalf("expected peer mismatch error, got %v", err)
	}

	// Same code should still work since mismatch aborted before deleting it.
	res, err := Pair(ctx, store, st, PairRequest{Code: code, SyncthingID: peerID, Model: "AYN Thor"})
	if err != nil {
		t.Fatalf("expected matching peer to pair cleanly, got %v", err)
	}
	if res.DeviceID != "thor" {
		t.Fatalf("unexpected device id %q", res.DeviceID)
	}
}

func TestBuildPlanAndSplitAndStatus(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	hubID := "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
	peerID := "THOR111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/system/status":
			json.NewEncoder(w).Encode(map[string]string{"myID": hubID})
		case "/rest/config/folders/savehub-thor-retro-saves":
			json.NewEncoder(w).Encode(map[string]string{"id": "savehub-thor-retro-saves", "label": "SaveHub Thor Saves"})
		case "/rest/config/folders/savehub-thor-retro-states":
			json.NewEncoder(w).Encode(map[string]string{"id": "savehub-thor-retro-states", "label": "SaveHub Thor States"})
		case "/rest/config/folders/savehub-thor-daisy":
			json.NewEncoder(w).Encode(map[string]string{"id": "savehub-thor-daisy", "label": "SaveHub Thor Pokedaisy"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	st := syncthing.New(srv.URL, "test-key")

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "shared_group",
		DisplayName: "Old Shared",
		RootPath:    "shared_group",
		Kind:        "shared",
		Members:     []string{peerID},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "thor",
		DisplayName: "AYN Thor",
		RootPath:    "savehub/thor",
		Folders: []db.DeviceFolder{
			{FolderID: "savehub-thor-retro-saves", SubPath: "retro/saves"},
			{FolderID: "savehub-thor-retro-states", SubPath: "retro/states"},
			{FolderID: "savehub-thor-daisy", SubPath: "daisy"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	err := profiles.Save(ctx, store, "thor", []profiles.Profile{
		{
			Layout: "retroarch",
			Base:   "retro",
			Cores: []profiles.Core{
				{Dir: "mGBA", Core: "mgba", Systems: []string{"gba", "gbc"}, Ext: ".srm"},
			},
		},
		{
			Layout: "pokedaisy",
			Base:   "daisy",
			Cores: []profiles.Core{
				{Core: "pokedaisy", Systems: []string{"gba"}, Ext: ".sav"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := db.InsertGame(ctx, store.DB, db.Game{ID: "gba/emerald", SystemID: "gba", CanonicalStem: "Pokemon Emerald"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSyncState(ctx, store.DB, "thor", db.SaveKey{GameID: "gba/emerald", SaveType: db.SaveBattery, CoreName: "mgba", Slot: db.SlotBattery}, "sha1", "sha1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSyncState(ctx, store.DB, "thor", db.SaveKey{GameID: "gba/emerald", SaveType: db.SaveState, CoreName: "mgba", Slot: 1}, "sha2", "sha2"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertConflict(ctx, store.DB, db.Conflict{
		SaveKey:        db.SaveKey{GameID: "gba/emerald", SaveType: db.SaveBattery, CoreName: "mgba", Slot: db.SlotBattery},
		DeviceID:       "thor",
		IncomingSHA256: "in",
		ExpectedSHA256: "exp",
		Reason:         db.ReasonDiverged,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertSplitJob(ctx, store.DB, db.SplitJob{
		GroupDeviceID:   "shared_group",
		MemberSyncthing: peerID,
		NewDeviceID:     "thor",
		Status:          "waiting_for_device",
		PlanJSON: `{"folders":[` +
			`{"old_folder_id":"old-saves","old_label":"Old Shared Saves","new_folder_id":"savehub-thor-retro-saves"},` +
			`{"old_folder_id":"old-daisy","old_label":"Old Pokedaisy","new_folder_id":"savehub-thor-daisy"}` +
			`]}`,
	}); err != nil {
		t.Fatal(err)
	}

	plan, err := BuildPlan(ctx, store, st, "thor")
	if err != nil {
		t.Fatal(err)
	}
	if !plan.SyncthingOK || plan.HubID != hubID {
		t.Fatalf("unexpected hub info: %+v", plan)
	}
	if !reflect.DeepEqual(plan.Apps, []string{"retroarch", "pokedaisy"}) {
		t.Fatalf("unexpected Apps: %v", plan.Apps)
	}
	if !reflect.DeepEqual(plan.Systems, []string{"gba", "gbc"}) {
		t.Fatalf("unexpected Systems: %v", plan.Systems)
	}
	if plan.GamesCount != 1 {
		t.Fatalf("expected 1 distinct game, got %d", plan.GamesCount)
	}
	if plan.OpenConflicts != 1 {
		t.Fatalf("expected 1 open conflict, got %d", plan.OpenConflicts)
	}
	if !plan.SplitPending || len(plan.Remove) != 2 {
		t.Fatalf("expected split pending with 2 removals, got pending=%v remove=%+v", plan.SplitPending, plan.Remove)
	}
	byID := map[string]PlanFolder{}
	for _, f := range plan.Folders {
		byID[f.FolderID] = f
	}
	if f := byID["savehub-thor-retro-saves"]; f.SuggestedPath != "/storage/emulated/0/RetroArch/saves" || f.Role != "saves" || f.App != "retroarch" || f.SubPath != "retro/saves" || f.Replaces != "old-saves" || f.Label != "SaveHub Thor Saves" {
		t.Fatalf("unexpected retro saves folder: %+v", f)
	}
	if f := byID["savehub-thor-retro-states"]; f.SuggestedPath != "/storage/emulated/0/RetroArch/states" || f.Role != "states" || f.App != "retroarch" {
		t.Fatalf("unexpected retro states folder: %+v", f)
	}
	if f := byID["savehub-thor-daisy"]; f.SuggestedPath != "/storage/emulated/0/Pokedaisy" || f.Role != "data" || f.App != "pokedaisy" || f.Replaces != "old-daisy" {
		t.Fatalf("unexpected pokedaisy folder: %+v", f)
	}

	// Status, SaveReport, PairedDeviceIDs, Unpair
	code, _, err := NewCode(ctx, store.DB, "thor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, nil, PairRequest{
		Code:          code,
		SyncthingID:   peerID,
		Model:         "AYN Thor",
		OSVersion:     "15",
		InstalledApps: []string{"com.retroarch", "com.retroarch.aarch64"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := SaveReport(ctx, store.DB, "thor", Report{
		InstalledApps: []string{"com.retroarch", "com.retroarch.aarch64", "com.pokedaisy.app"},
		LocalFolders:  []json.RawMessage{json.RawMessage(`{"id":"savehub-thor-retro-saves","path":"/storage/emulated/0/RetroArch/saves"}`)},
		Log:           []string{"Added hub device", "Configured RetroArch saves"},
		Model:         "AYN Thor Pro",
		OSVersion:     "16",
	}); err != nil {
		t.Fatal(err)
	}

	status := GetStatus(ctx, store.DB, "thor")
	if !status.Paired || status.Model != "AYN Thor Pro" || status.OSVersion != "16" || status.SyncthingID != peerID {
		t.Fatalf("unexpected status: %+v", status)
	}
	if !reflect.DeepEqual(status.InstalledApps, []string{"retroarch", "pokedaisy"}) {
		t.Fatalf("expected deduplicated installed apps [retroarch pokedaisy], got %v", status.InstalledApps)
	}
	if !reflect.DeepEqual(status.InstalledPackages, []string{"com.retroarch", "com.retroarch.aarch64", "com.pokedaisy.app"}) {
		t.Fatalf("unexpected raw installed packages: %v", status.InstalledPackages)
	}
	if len(status.Report) == 0 {
		t.Fatal("expected report JSON saved")
	}

	paired := PairedDeviceIDs(ctx, store.DB)
	if !paired["thor"] || paired["shared_group"] {
		t.Fatalf("unexpected PairedDeviceIDs: %+v", paired)
	}

	if err := Unpair(ctx, store.DB, "thor"); err != nil {
		t.Fatal(err)
	}
	if s2 := GetStatus(ctx, store.DB, "thor"); s2.Paired || len(s2.InstalledApps) != 0 || len(s2.InstalledPackages) != 0 {
		t.Fatalf("expected unpaired empty status, got %+v", s2)
	}
}

func TestSyncModeDirectRootsAndFileHelpers(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "retroid",
		DisplayName: "Retroid Pocket 5",
		RootPath:    "retroid",
	}); err != nil {
		t.Fatal(err)
	}
	if err := profiles.Save(ctx, store, "retroid", []profiles.Profile{
		{
			Layout: "retroarch",
			Base:   "retro",
			Cores:  []profiles.Core{{Dir: "mGBA", Core: "mgba", Systems: []string{"gba"}, Ext: ".srm"}},
		},
		{
			Layout: "pokedaisy",
			Base:   "daisy",
			Cores:  []profiles.Core{{Core: "pokedaisy", Systems: []string{"gba"}, Ext: ".sav"}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	code, _, err := NewCode(ctx, store.DB, "retroid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pair(ctx, store, nil, PairRequest{Code: code, SyncMode: "direct", Model: "RP5"}); err != nil {
		t.Fatal(err)
	}
	if !db.IsCompanionDirectSync(ctx, store.DB, "retroid") {
		t.Fatal("expected IsCompanionDirectSync true after pairing with sync_mode=direct")
	}

	if err := SetSyncMode(ctx, store.DB, "retroid", "bogus"); err == nil {
		t.Fatal("expected invalid sync_mode error")
	}
	if err := SetSyncMode(ctx, store.DB, "retroid", "syncthing"); err != nil {
		t.Fatal(err)
	}
	if db.IsCompanionDirectSync(ctx, store.DB, "retroid") {
		t.Fatal("expected IsCompanionDirectSync false after switching to syncthing")
	}
	if err := SetSyncMode(ctx, store.DB, "retroid", "direct"); err != nil {
		t.Fatal(err)
	}

	plan, err := BuildPlan(ctx, store, nil, "retroid")
	if err != nil {
		t.Fatal(err)
	}
	if plan.SyncMode != SyncModeDirect {
		t.Fatalf("expected plan.SyncMode=direct, got %q", plan.SyncMode)
	}
	if len(plan.DirectRoots) != 2 {
		t.Fatalf("expected 2 DirectRoots, got %+v", plan.DirectRoots)
	}
	if plan.DirectRoots[0].SubPath != "retro" || plan.DirectRoots[0].SuggestedPath != "/storage/emulated/0/RetroArch" {
		t.Fatalf("unexpected first DirectRoot: %+v", plan.DirectRoots[0])
	}
	if plan.DirectRoots[1].SubPath != "daisy" || plan.DirectRoots[1].SuggestedPath != "/storage/emulated/0/Pokedaisy" {
		t.Fatalf("unexpected second DirectRoot: %+v", plan.DirectRoots[1])
	}
	if ps := plan.DirectRoots[0].Parts; len(ps) != 2 || ps[0].SubPath != "retro/saves" || ps[1].SubPath != "retro/states" ||
		ps[1].SuggestedPath != "/storage/emulated/0/RetroArch/states" || ps[0].ID == ps[1].ID {
		t.Fatalf("saves and states should be linkable on their own: %+v", ps)
	}

	// File path hygiene & WriteDirectUpload zero-data-loss conflict guard
	for _, bad := range []string{"", "/abs/path.srm", "../escape.srm", ".stfolder/x", "foo.sync-conflict-20260101-120000-ABCDEFG.srm"} {
		if _, err := CleanDirectRelPath(bad); err == nil {
			t.Fatalf("expected CleanDirectRelPath(%q) to fail", bad)
		}
	}

	root := t.TempDir()
	if _, err := WriteDirectUpload(root, "retro/saves/mGBA/Emerald.srm", nil, 0, ""); err == nil {
		t.Fatal("expected 0-byte upload rejection")
	}
	v1 := []byte("SAVE-V1")
	r1, err := WriteDirectUpload(root, "retro/saves/mGBA/Emerald.srm", v1, 1700000000, "")
	if err != nil {
		t.Fatal(err)
	}
	if r1.Conflict || r1.Unchanged || r1.SHA256 != vault.HashBytes(v1) {
		t.Fatalf("unexpected initial upload result: %+v", r1)
	}

	// Uploading identical bytes returns Unchanged=true.
	rSame, err := WriteDirectUpload(root, "retro/saves/mGBA/Emerald.srm", v1, 1700000001, "")
	if err != nil || !rSame.Unchanged {
		t.Fatalf("expected Unchanged=true, got %+v err=%v", rSame, err)
	}

	// Uploading different bytes with mismatched/empty base_sha256 writes a conflict sibling and leaves v1 untouched.
	vConf := []byte("SAVE-CONFLICT")
	rConf, err := WriteDirectUpload(root, "retro/saves/mGBA/Emerald.srm", vConf, 1700000100, "deadbeef")
	if err != nil {
		t.Fatal(err)
	}
	if !rConf.Conflict || !strings.Contains(rConf.WrittenRel, ".sync-conflict-") || !strings.HasSuffix(rConf.WrittenRel, "-ANDROID.srm") {
		t.Fatalf("expected conflict sibling upload, got %+v", rConf)
	}
	origOnDisk, _ := os.ReadFile(filepath.Join(root, "retro", "saves", "mGBA", "Emerald.srm"))
	if string(origOnDisk) != "SAVE-V1" {
		t.Fatalf("original file must remain untouched, got %q", origOnDisk)
	}

	// Sending it again keeps one copy, and the listing says it is waiting.
	again, err := WriteDirectUpload(root, "retro/saves/mGBA/Emerald.srm", vConf, 1700000200, "deadbeef")
	if err != nil || !again.Conflict || again.WrittenRel != rConf.WrittenRel {
		t.Fatalf("expected the same conflict copy, got %+v err=%v", again, err)
	}
	if l, err := ListDeviceFiles(root); err != nil || len(l) != 1 || len(l[0].Conflicts) != 1 || l[0].Conflicts[0] != rConf.SHA256 {
		t.Fatalf("listing should name the waiting version: %+v err=%v", l, err)
	}

	// Uploading with matching base_sha256 replaces cleanly.
	v2 := []byte("SAVE-V2")
	r2, err := WriteDirectUpload(root, "retro/saves/mGBA/Emerald.srm", v2, 1700000200, r1.SHA256)
	if err != nil || r2.Conflict || r2.Unchanged {
		t.Fatalf("expected clean update with matching baseSHA, got %+v err=%v", r2, err)
	}
	listed, err := ListDeviceFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].RelPath != "retro/saves/mGBA/Emerald.srm" || listed[0].SHA256 != r2.SHA256 {
		t.Fatalf("ListDeviceFiles should skip conflict copy and list main save: %+v", listed)
	}
}

func TestSuggestLongestBasePrefixWins(t *testing.T) {
	profs := []profiles.Profile{
		{Layout: "retroarch", Base: ""},
		{Layout: "pokedaisy", Base: "pokedaisy"},
	}

	app, role, local := suggest(profs, "saves")
	if app != "retroarch" || role != "saves" || local != "/storage/emulated/0/RetroArch/saves" {
		t.Fatalf("saves suggestion mismatch: app=%q role=%q local=%q", app, role, local)
	}

	app, role, local = suggest(profs, "states")
	if app != "retroarch" || role != "states" || local != "/storage/emulated/0/RetroArch/states" {
		t.Fatalf("states suggestion mismatch: app=%q role=%q local=%q", app, role, local)
	}

	app, role, local = suggest(profs, "pokedaisy")
	if app != "pokedaisy" || role != "data" || local != "/storage/emulated/0/Pokedaisy" {
		t.Fatalf("pokedaisy suggestion mismatch: app=%q role=%q local=%q", app, role, local)
	}
}
