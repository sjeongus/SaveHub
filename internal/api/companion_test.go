package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/engine"
)

func TestCompanionHTTPFlow(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "savehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "ayn_thor",
		DisplayName: "AYN Thor",
		RootPath:    "ayn_thor",
		Folders:     []db.DeviceFolder{{FolderID: "fld-thor"}},
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		DBPath:     filepath.Join(tmp, "savehub.db"),
		DataDir:    filepath.Join(tmp, "data"),
		DevicesDir: filepath.Join(tmp, "devices"),
		CoversDir:  filepath.Join(tmp, "covers"),
		Debounce:   time.Second,
	}
	eng := engine.New(cfg, store, nil, slog.New(slog.DiscardHandler))
	if err := eng.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(New(eng, nil, slog.New(slog.DiscardHandler), http.NotFoundHandler()))
	defer srv.Close()

	// 1. Issue pairing code
	resp, err := http.Post(srv.URL+"/api/devices/ayn_thor/companion/code", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var codeRes struct {
		Code      string `json:"code"`
		ExpiresAt int64  `json:"expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&codeRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(codeRes.Code) != 6 {
		t.Fatalf("unexpected code response: status=%d body=%+v", resp.StatusCode, codeRes)
	}

	// 2. Pair companion app
	pairBody, _ := json.Marshal(map[string]any{
		"code":                codeRes.Code,
		"syncthing_device_id": "THOR111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG",
		"model":               "AYN Thor",
		"os_version":          "15",
		"installed_packages":  []string{"com.retroarch.aarch64"},
	})
	resp, err = http.Post(srv.URL+"/api/companion/pair", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatal(err)
	}
	var pairRes struct {
		Token      string `json:"token"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pairRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || pairRes.Token == "" || pairRes.DeviceID != "ayn_thor" {
		t.Fatalf("unexpected pair response: status=%d body=%+v", resp.StatusCode, pairRes)
	}

	// 3. Fetch companion plan with bearer token
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/companion/plan", nil)
	req.Header.Set("Authorization", "Bearer "+pairRes.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var planRes struct {
		DeviceID string `json:"device_id"`
		Folders  []struct {
			FolderID string `json:"folder_id"`
		} `json:"folders"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&planRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || planRes.DeviceID != "ayn_thor" || len(planRes.Folders) != 1 || planRes.Folders[0].FolderID != "fld-thor" {
		t.Fatalf("unexpected plan response: status=%d body=%+v", resp.StatusCode, planRes)
	}

	// 4. Send companion report
	repBody, _ := json.Marshal(map[string]any{
		"installed_packages": []string{"com.retroarch.aarch64", "com.pokedaisy.app"},
		"local_folders":      []map[string]any{{"id": "fld-thor", "path": "/storage/emulated/0/RetroArch"}},
		"log":                []string{"Applied fld-thor"},
		"model":              "AYN Thor",
		"os_version":         "16",
	})
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/companion/report", bytes.NewReader(repBody))
	req.Header.Set("Authorization", "Bearer "+pairRes.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("report failed: status=%d", resp.StatusCode)
	}

	// 5. Inspect device companion status
	resp, err = http.Get(srv.URL + "/api/devices/ayn_thor/companion")
	if err != nil {
		t.Fatal(err)
	}
	var stRes struct {
		Paired        bool     `json:"paired"`
		OSVersion     string   `json:"os_version"`
		InstalledApps []string `json:"installed_apps"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&stRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !stRes.Paired || stRes.OSVersion != "16" || len(stRes.InstalledApps) != 2 {
		t.Fatalf("unexpected companion status: status=%d body=%+v", resp.StatusCode, stRes)
	}

	// 6. Verify overview & device detail expose companion flags
	resp, err = http.Get(srv.URL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	var ovRes struct {
		Devices []struct {
			ID              string `json:"id"`
			CompanionPaired bool   `json:"companion_paired"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ovRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(ovRes.Devices) != 1 || !ovRes.Devices[0].CompanionPaired {
		t.Fatalf("unexpected overview: status=%d body=%+v", resp.StatusCode, ovRes)
	}

	resp, err = http.Get(srv.URL + "/api/devices/ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	var detRes struct {
		Companion struct {
			Paired bool `json:"paired"`
		} `json:"companion"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&detRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !detRes.Companion.Paired {
		t.Fatalf("unexpected device detail: status=%d body=%+v", resp.StatusCode, detRes)
	}

	// 7. Unpair and ensure token is rejected with 401
	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/api/devices/ayn_thor/companion", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unpair failed: status=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/companion/plan", nil)
	req.Header.Set("Authorization", "Bearer "+pairRes.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after unpair, got %d", resp.StatusCode)
	}
}

func TestCompanionDirectSyncHTTPFlow(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "savehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "rp5",
		DisplayName: "Retroid Pocket 5",
		RootPath:    "rp5",
	}); err != nil {
		t.Fatal(err)
	}
	ad, err := adapter.FromPreset("retroarch", "rp5", "gba", "mgba", "mGBA", ".srm")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertAdapter(ctx, store.DB, ad); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertGame(ctx, store.DB, db.Game{
		ID:            "gba/pokemon_emerald",
		SystemID:      "gba",
		CanonicalStem: "Pokemon Emerald",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSubscription(ctx, store.DB, db.Subscription{
		DeviceID:    "rp5",
		SystemID:    "gba",
		SyncBattery: true,
		Mode:        "include",
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		DBPath:     filepath.Join(tmp, "savehub.db"),
		DataDir:    filepath.Join(tmp, "data"),
		DevicesDir: filepath.Join(tmp, "devices"),
		CoversDir:  filepath.Join(tmp, "covers"),
		Debounce:   time.Second,
	}
	eng := engine.New(cfg, store, nil, slog.New(slog.DiscardHandler))
	if err := eng.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(New(eng, nil, slog.New(slog.DiscardHandler), http.NotFoundHandler()))
	defer srv.Close()

	// Issue pairing code and pair in syncthing mode initially, then switch to direct mode.
	resp, err := http.Post(srv.URL+"/api/devices/rp5/companion/code", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var codeRes struct {
		Code string `json:"code"`
	}
	json.NewDecoder(resp.Body).Decode(&codeRes)
	resp.Body.Close()

	pairBody, _ := json.Marshal(map[string]any{"code": codeRes.Code, "model": "Retroid Pocket 5", "os_version": "15"})
	resp, err = http.Post(srv.URL+"/api/companion/pair", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatal(err)
	}
	var pairRes struct {
		Token string `json:"token"`
	}
	json.NewDecoder(resp.Body).Decode(&pairRes)
	resp.Body.Close()
	tok := pairRes.Token

	// Switch mode -> direct
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/companion/mode", strings.NewReader(`{"sync_mode":"direct"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !db.IsCompanionDirectSync(ctx, store.DB, "rp5") {
		t.Fatalf("expected direct mode enabled, status=%d", resp.StatusCode)
	}

	// Reject 0-byte upload & path traversal
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/companion/file?path="+url.QueryEscape("saves/mGBA/Pokemon Emerald.srm"), bytes.NewReader(nil))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for 0-byte upload, got %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/companion/file?path="+url.QueryEscape("../evil.srm"), strings.NewReader("abc"))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal, got %d", resp.StatusCode)
	}

	// Upload new save -> 200 promoted
	v1 := bytes.Repeat([]byte("EMERALD-SAVE-1"), 512)
	rel := "saves/mGBA/Pokemon Emerald.srm"
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/companion/file?path="+url.QueryEscape(rel)+"&mtime=1700000000", bytes.NewReader(v1))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up1 struct {
		OK      bool   `json:"ok"`
		SHA256  string `json:"sha256"`
		Outcome string `json:"outcome"`
	}
	json.NewDecoder(resp.Body).Decode(&up1)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !up1.OK || up1.Outcome != "promoted" {
		t.Fatalf("unexpected upload 1 response: status=%d body=%+v", resp.StatusCode, up1)
	}

	// List files -> shows uploaded save
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/companion/files", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var listRes struct {
		Files []struct {
			RelPath string `json:"rel_path"`
			SHA256  string `json:"sha256"`
			Size    int64  `json:"size"`
		} `json:"files"`
	}
	json.NewDecoder(resp.Body).Decode(&listRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(listRes.Files) != 1 || listRes.Files[0].SHA256 != up1.SHA256 {
		t.Fatalf("unexpected files list: status=%d body=%+v", resp.StatusCode, listRes)
	}

	// Download file -> exact bytes + SHA header
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/companion/file?path="+url.QueryEscape(rel), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-SaveHub-SHA256") != up1.SHA256 || !bytes.Equal(gotBytes, v1) {
		t.Fatalf("unexpected download: status=%d hdr=%q len=%d", resp.StatusCode, resp.Header.Get("X-SaveHub-SHA256"), len(gotBytes))
	}

	// Update with matching base_sha256 -> 200 promoted
	v2 := bytes.Repeat([]byte("EMERALD-SAVE-2"), 512)
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/companion/file?path="+url.QueryEscape(rel)+"&base_sha256="+up1.SHA256, bytes.NewReader(v2))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up2 struct {
		OK     bool   `json:"ok"`
		SHA256 string `json:"sha256"`
	}
	json.NewDecoder(resp.Body).Decode(&up2)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !up2.OK {
		t.Fatalf("unexpected upload 2: status=%d body=%+v", resp.StatusCode, up2)
	}

	// Upload with stale/mismatched base_sha256 -> 409 conflict, original untouched, conflict row opened
	v3 := bytes.Repeat([]byte("EMERALD-STALE-3"), 512)
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/api/companion/file?path="+url.QueryEscape(rel)+"&base_sha256="+up1.SHA256, bytes.NewReader(v3))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var upConf struct {
		Conflict     bool   `json:"conflict"`
		ConflictPath string `json:"conflict_path"`
		HubSHA256    string `json:"hub_sha256"`
		Outcome      string `json:"outcome"`
	}
	json.NewDecoder(resp.Body).Decode(&upConf)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !upConf.Conflict || upConf.HubSHA256 != up2.SHA256 || upConf.Outcome != "conflict_copy" {
		t.Fatalf("expected 409 conflict_copy, got status=%d body=%+v", resp.StatusCode, upConf)
	}
	hubOnDisk, _ := os.ReadFile(filepath.Join(cfg.DevicesDir, "rp5", "saves", "mGBA", "Pokemon Emerald.srm"))
	if !bytes.Equal(hubOnDisk, v2) {
		t.Fatal("hub active file on disk must remain untouched on conflict upload")
	}
	openConfs, err := db.ListConflicts(ctx, store.DB, db.StatusOpen)
	if err != nil || len(openConfs) != 1 {
		t.Fatalf("expected 1 open conflict in DB, got %d err=%v", len(openConfs), err)
	}

	// The listing names the waiting version until it is settled, however often it is sent.
	waiting := func() []string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/companion/files", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var l struct {
			Files []struct {
				RelPath   string   `json:"rel_path"`
				Conflicts []string `json:"conflicts"`
			} `json:"files"`
		}
		json.NewDecoder(resp.Body).Decode(&l)
		for _, f := range l.Files {
			if f.RelPath == rel {
				if f.Conflicts == nil {
					t.Fatal("conflicts must be a list even when empty")
				}
				return f.Conflicts
			}
		}
		t.Fatal("save missing from listing")
		return nil
	}
	send := func() {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/companion/file?path="+url.QueryEscape(rel)+"&base_sha256="+up1.SHA256, bytes.NewReader(v3))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	send()
	if w := waiting(); len(w) != 1 {
		t.Fatalf("expected one waiting version, got %v", w)
	}
	// A repeat left by an older hub goes too.
	extra := filepath.Join(cfg.DevicesDir, "rp5", "saves", "mGBA", "Pokemon Emerald.sync-conflict-20250101-000000-ANDROID.srm")
	if err := os.WriteFile(extra, v3, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.ResolveConflict(ctx, openConfs[0].ID, engine.ActionKeepActive); err != nil {
		t.Fatal(err)
	}
	if w := waiting(); len(w) != 0 {
		t.Fatalf("settled, but still waiting: %v", w)
	}
	// Sent once more after the choice: already decided, so it does not wait again.
	send()
	if w := waiting(); len(w) != 0 {
		t.Fatalf("already decided, but waiting: %v", w)
	}
}
