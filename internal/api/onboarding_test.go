package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/migrate"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
)

// fakeSyncthing is just enough of Syncthing's REST API for onboarding.
type fakeSyncthing struct {
	mu      sync.Mutex
	hubID   string
	devices map[string]string         // id -> name
	pending map[string]string         // pending device id -> name
	folders map[string]map[string]any // id -> config
	remote  map[string]string         // folder -> remoteState for the peer
}

func (f *fakeSyncthing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	enc := json.NewEncoder(w)
	p := r.URL.Path
	switch {
	case p == "/rest/system/ping":
		enc.Encode(map[string]string{"ping": "pong"})
	case p == "/rest/system/status":
		enc.Encode(map[string]string{"myID": f.hubID})
	case p == "/rest/system/connections":
		c := map[string]any{}
		for id := range f.devices {
			c[id] = map[string]any{"connected": true, "address": "tcp://192.168.1.20:22000"}
		}
		enc.Encode(map[string]any{"connections": c})
	case p == "/rest/config/devices" && r.Method == http.MethodGet:
		out := []map[string]string{{"deviceID": f.hubID, "name": "nas"}}
		for id, n := range f.devices {
			out = append(out, map[string]string{"deviceID": id, "name": n})
		}
		enc.Encode(out)
	case p == "/rest/config/devices" && r.Method == http.MethodPost:
		var d map[string]any
		json.NewDecoder(r.Body).Decode(&d)
		id, _ := d["deviceID"].(string)
		f.devices[id], _ = d["name"].(string)
		delete(f.pending, id)
	case p == "/rest/config/defaults/device", p == "/rest/config/defaults/folder":
		enc.Encode(map[string]any{})
	case p == "/rest/cluster/pending/devices":
		out := map[string]any{}
		for id, n := range f.pending {
			out[id] = map[string]any{"name": n, "address": "192.168.1.20:22000", "time": time.Now()}
		}
		enc.Encode(out)
	case p == "/rest/cluster/pending/folders":
		enc.Encode(map[string]any{})
	case p == "/rest/config/folders" && r.Method == http.MethodGet:
		out := []map[string]any{}
		for _, c := range f.folders {
			out = append(out, c)
		}
		enc.Encode(out)
	case p == "/rest/config/folders" && r.Method == http.MethodPost:
		var c map[string]any
		json.NewDecoder(r.Body).Decode(&c)
		f.folders[c["id"].(string)] = c
	case strings.HasPrefix(p, "/rest/config/folders/"):
		c, ok := f.folders[strings.TrimPrefix(p, "/rest/config/folders/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		enc.Encode(c)
	case p == "/rest/db/completion":
		st := f.remote[r.URL.Query().Get("folder")]
		if st == "" {
			st = "notSharing"
		}
		enc.Encode(map[string]any{"completion": 100, "remoteState": st})
	case p == "/rest/system/browse":
		enc.Encode([]string{})
	default:
		http.NotFound(w, r)
	}
}

func TestOnboardNewSyncthingDevice(t *testing.T) {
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
	const peer = "THOR222-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
	fake := &fakeSyncthing{hubID: "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG",
		devices: map[string]string{}, pending: map[string]string{peer: "Thor"}, folders: map[string]map[string]any{}, remote: map[string]string{}}
	stSrv := httptest.NewServer(fake)
	defer stSrv.Close()
	st := syncthing.New(stSrv.URL, "k")

	devicesDir := filepath.Join(tmp, "devices")
	os.MkdirAll(filepath.Join(devicesDir, "savehub"), 0o755)
	migrate.SetHubPathOverride("/config")
	t.Cleanup(func() { migrate.SetHubPathOverride("") })

	cfg := config.Config{DBPath: filepath.Join(tmp, "savehub.db"), DataDir: filepath.Join(tmp, "data"), DevicesDir: devicesDir, CoversDir: filepath.Join(tmp, "covers"), Debounce: time.Second}
	eng := engine.New(cfg, store, nil, slog.New(slog.DiscardHandler))
	if err := eng.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(eng, st, slog.New(slog.DiscardHandler), http.NotFoundHandler()))
	defer srv.Close()
	call := func(method, path string, body any, out any) {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			json.NewEncoder(&b).Encode(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, &b)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			var e map[string]any
			json.NewDecoder(resp.Body).Decode(&e)
			t.Fatalf("%s %s: %d %v", method, path, resp.StatusCode, e)
		}
		if out != nil {
			json.NewDecoder(resp.Body).Decode(out)
		}
	}

	// 1. The wizard sees the device asking to connect.
	var ob struct {
		Syncthing obSyncthing     `json:"syncthing"`
		HubPath   migrate.HubPath `json:"hub_path"`
		Peers     []obPeer        `json:"peers"`
	}
	call("GET", "/api/onboarding", nil, &ob)
	if !ob.Syncthing.OK || !ob.HubPath.Found || len(ob.Peers) != 1 || !ob.Peers[0].Pending {
		t.Fatalf("onboarding = %+v", ob)
	}

	// 2. Add it as a new device.
	var d db.Device
	call("POST", "/api/onboarding/devices", map[string]string{"name": "AYN Thor", "os": "android", "syncthing_id": peer}, &d)
	if d.ID != "ayn_thor" || d.RootPath != "savehub/ayn_thor" || fake.devices[peer] != "AYN Thor" {
		t.Fatalf("device = %+v, syncthing devices = %v", d, fake.devices)
	}

	// 3. Pick apps: the recommendation works without any files, then saving creates folders.
	var rec struct {
		Profiles []profiles.Profile `json:"profiles"`
	}
	call("GET", "/api/devices/ayn_thor/recommended-apps?layouts=retroarch,pokedaisy", nil, &rec)
	if len(rec.Profiles) != 2 || len(rec.Profiles[0].Cores) == 0 || rec.Profiles[0].Base != "" || rec.Profiles[1].Base != "pokedaisy" {
		t.Fatalf("recommended = %+v", rec.Profiles)
	}
	call("PUT", "/api/devices/ayn_thor/apps", map[string]any{"profiles": rec.Profiles}, nil)
	got, _ := db.GetDevice(ctx, store.DB, "ayn_thor")
	if len(got.Folders) != 4 {
		t.Fatalf("want 4 folders (RetroArch + Pokedaisy saves/states), got %+v", got.Folders)
	}
	if p := fake.folders["savehub-ayn-thor-pokedaisy-saves"]["path"]; p != "/config/savehub/ayn_thor/pokedaisy/saves" {
		t.Fatalf("pokedaisy saves folder path = %v", p)
	}

	// 4. Connection reports the device still has to accept them, then accepted.
	var conn struct {
		Connected bool         `json:"connected"`
		Folders   []connFolder `json:"folders"`
	}
	call("GET", "/api/devices/ayn_thor/connection", nil, &conn)
	if !conn.Connected || len(conn.Folders) != 4 || conn.Folders[0].State != "waiting" || conn.Folders[0].App == "" {
		t.Fatalf("connection = %+v", conn)
	}
	fake.mu.Lock()
	for id := range fake.folders {
		fake.remote[id] = "valid"
	}
	fake.mu.Unlock()
	call("GET", "/api/devices/ayn_thor/connection", nil, &conn)
	for _, f := range conn.Folders {
		if f.State != "accepted" {
			t.Fatalf("folder %s state %s", f.ID, f.State)
		}
	}

	// 5. The device no longer shows as an unknown peer.
	call("GET", "/api/onboarding", nil, &ob)
	if len(ob.Peers) != 0 {
		t.Fatalf("peer still listed: %+v", ob.Peers)
	}

	// 6. What syncs: GBA saves are shared by RetroArch and Pokedaisy with a rename.
	var compat struct {
		Systems []compatSystem `json:"systems"`
	}
	call("GET", "/api/devices/ayn_thor/compat", nil, &compat)
	var gba *compatSystem
	for i := range compat.Systems {
		if compat.Systems[i].ID == "gba" {
			gba = &compat.Systems[i]
		}
	}
	if gba == nil || len(gba.SavesHere) < 2 || len(gba.Notes) == 0 {
		t.Fatalf("gba compat = %+v", gba)
	}
}
