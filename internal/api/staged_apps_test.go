package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/profiles"
)

func TestStagedAppsPreviewInViews(t *testing.T) {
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
		ID:          "thor",
		DisplayName: "AYN Thor",
		RootPath:    "thor",
		Folders:     []db.DeviceFolder{{FolderID: "fld-thor"}},
	}); err != nil {
		t.Fatal(err)
	}
	retro := profiles.Profile{
		Layout: "retroarch",
		Cores: []profiles.Core{{
			Dir:     "mGBA",
			Core:    "mgba",
			Systems: []string{"gba"},
			Ext:     ".srm",
		}},
	}
	if err := profiles.Save(ctx, store, "thor", []profiles.Profile{retro}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertGame(ctx, store.DB, db.Game{
		ID:            "gba/pokemon_unbound",
		SystemID:      "gba",
		CanonicalStem: "Pokemon Unbound",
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

	pokedaisy := profiles.Profile{
		Layout: "pokedaisy",
		Cores: []profiles.Core{{
			Core:    "pokedaisy",
			Systems: []string{"gba", "gb", "gbc"},
			Ext:     ".sav",
		}},
	}
	body, _ := json.Marshal(map[string]any{
		"profiles": []profiles.Profile{retro, pokedaisy},
		"stage":    true,
	})
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/devices/thor/apps", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stage apps failed: status=%d", resp.StatusCode)
	}

	// Database adapters must remain unchanged until "Apply changes" runs.
	appliedAds, err := db.AdaptersForDevice(ctx, store.DB, "thor")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range appliedAds {
		if a.CoreName == "pokedaisy" {
			t.Fatalf("staged pokedaisy adapter should not be written to device_adapters yet")
		}
	}

	// Device detail should preview "Pokedaisy" in apps.
	resp, err = http.Get(srv.URL + "/api/devices/thor")
	if err != nil {
		t.Fatal(err)
	}
	var devRes struct {
		Apps []string `json:"apps"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&devRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !slices.Contains(devRes.Apps, "Pokedaisy") {
		t.Fatalf("expected Pokedaisy in device apps preview, got status=%d apps=%v", resp.StatusCode, devRes.Apps)
	}

	// System games endpoint should offer "pokedaisy" in Play in ... apps dropdown.
	resp, err = http.Get(srv.URL + "/api/devices/thor/systems/gba")
	if err != nil {
		t.Fatal(err)
	}
	var sysRes struct {
		Apps []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&sysRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	foundPokedaisy := false
	for _, a := range sysRes.Apps {
		if a.ID == "pokedaisy" && a.Name == "Pokedaisy" {
			foundPokedaisy = true
		}
	}
	if resp.StatusCode != http.StatusOK || !foundPokedaisy {
		t.Fatalf("expected pokedaisy in system apps dropdown, got status=%d apps=%+v", resp.StatusCode, sysRes.Apps)
	}

	// Overview device card should preview "Pokedaisy" as well.
	resp, err = http.Get(srv.URL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	var ovRes struct {
		Devices []struct {
			ID   string   `json:"id"`
			Apps []string `json:"apps"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ovRes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(ovRes.Devices) != 1 || !slices.Contains(ovRes.Devices[0].Apps, "Pokedaisy") {
		t.Fatalf("expected Pokedaisy in overview card preview, got status=%d devices=%+v", resp.StatusCode, ovRes.Devices)
	}
}
