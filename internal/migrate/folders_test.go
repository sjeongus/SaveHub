package migrate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"savehub/internal/db"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
)

func TestEnsureProfileFolders(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "savehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	const hubID = "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
	const peerID = "THOR222-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"

	if err := db.UpsertDevice(ctx, store.DB, db.Device{
		ID:          "ayn_thor",
		DisplayName: "AYN Thor",
		RootPath:    "savehub/ayn_thor",
		Folders: []db.DeviceFolder{
			{FolderID: "savehub-ayn-thor-saves", SubPath: "saves"},
			{FolderID: "savehub-ayn-thor-states", SubPath: "states"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	folders := map[string]map[string]any{
		"savehub-ayn-thor-saves": {
			"id":    "savehub-ayn-thor-saves",
			"label": "SaveHub AYN Thor ra-saves",
			"path":  "~/savehub/ayn_thor/saves",
			"type":  "sendreceive",
			"devices": []map[string]string{
				{"deviceID": hubID},
				{"deviceID": peerID},
			},
		},
		"savehub-ayn-thor-states": {
			"id":    "savehub-ayn-thor-states",
			"label": "SaveHub AYN Thor ra-states",
			"path":  "~/savehub/ayn_thor/states",
			"type":  "sendreceive",
			"devices": []map[string]string{
				{"deviceID": hubID},
				{"deviceID": peerID},
			},
		},
	}
	addCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			json.NewEncoder(w).Encode(map[string]string{"myID": hubID})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/defaults/folder":
			json.NewEncoder(w).Encode(map[string]any{"type": "sendreceive"})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			f, ok := folders[id]
			if !ok {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(f)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/config/folders":
			var f map[string]any
			if err := json.NewDecoder(r.Body).Decode(&f); err != nil {
				t.Fatal(err)
			}
			id, _ := f["id"].(string)
			folders[id] = f
			addCalls++
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st := syncthing.New(srv.URL, "k")
	devicesDir := filepath.Join(tmp, "devices")

	retro := profiles.Profile{
		Layout: "retroarch",
		Base:   "",
		Cores:  []profiles.Core{{Dir: "mGBA", Core: "mgba", Systems: []string{"gba"}, Ext: ".srm"}},
	}
	// 1. Existing RetroArch at base="" is already covered by saves/ + states/: 0 new folders.
	created, err := EnsureProfileFolders(ctx, store, st, devicesDir, "ayn_thor", []profiles.Profile{retro})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 || addCalls != 0 {
		t.Fatalf("expected 0 folders for retroarch at root, got created=%v addCalls=%d", created, addCalls)
	}

	// 2. Adding Pokedaisy at base="pokedaisy" creates one folder for its saves and one for its states.
	daisy := profiles.Profile{
		Layout: "pokedaisy",
		Base:   "pokedaisy",
		Cores:  []profiles.Core{{Core: "pokedaisy", Systems: []string{"gba", "gb", "gbc"}, Ext: ".sav"}},
	}
	created, err = EnsureProfileFolders(ctx, store, st, devicesDir, "ayn_thor", []profiles.Profile{retro, daisy})
	if err != nil {
		t.Fatal(err)
	}
	wantID := "savehub-ayn-thor-pokedaisy-saves"
	if len(created) != 2 || created[0] != wantID || addCalls != 2 {
		t.Fatalf("expected [%s] created once, got created=%v addCalls=%d", wantID, created, addCalls)
	}

	mu.Lock()
	createdCfg := folders[wantID]
	mu.Unlock()
	if createdCfg["path"] != "~/savehub/ayn_thor/pokedaisy/saves" {
		t.Fatalf("unexpected hub folder path: %v", createdCfg["path"])
	}
	if _, err := os.Stat(filepath.Join(devicesDir, "savehub", "ayn_thor", "pokedaisy", "saves")); err != nil {
		t.Fatalf("expected local devices directory created: %v", err)
	}

	d, err := db.GetDevice(ctx, store.DB, "ayn_thor")
	if err != nil {
		t.Fatal(err)
	}
	foundReg := false
	for _, f := range d.Folders {
		if f.FolderID == wantID && f.SubPath == "pokedaisy/saves" {
			foundReg = true
		}
	}
	if !foundReg {
		t.Fatalf("expected %s mapped at subpath pokedaisy in device_folders, got %+v", wantID, d.Folders)
	}

	// 3. Re-running is idempotent.
	created2, err := EnsureProfileFolders(ctx, store, st, devicesDir, "ayn_thor", []profiles.Profile{retro, daisy})
	if err != nil {
		t.Fatal(err)
	}
	if len(created2) != 0 || addCalls != 2 {
		t.Fatalf("expected idempotent re-run, got created=%v addCalls=%d", created2, addCalls)
	}
}
