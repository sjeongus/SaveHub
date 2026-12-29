package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/migrate"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
)

// blankHub is a brand new SaveHub: no games, no devices.
type blankHub struct {
	t     *testing.T
	store *db.Store
	cfg   config.Config
	url   string
}

func newBlankHub(t *testing.T, st *syncthing.Client) *blankHub {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "savehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DBPath: filepath.Join(tmp, "savehub.db"), DataDir: filepath.Join(tmp, "data"), DevicesDir: filepath.Join(tmp, "devices"), CoversDir: filepath.Join(tmp, "covers")}
	eng := engine.New(cfg, store, nil, slog.New(slog.DiscardHandler))
	if err := eng.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	go eng.Run(ctx)
	srv := httptest.NewServer(New(eng, st, slog.New(slog.DiscardHandler), http.NotFoundHandler()))
	t.Cleanup(func() {
		srv.Close()
		cancel()
		time.Sleep(50 * time.Millisecond)
		store.Close()
	})
	return &blankHub{t, store, cfg, srv.URL}
}

func (h *blankHub) call(token, method, path string, body any, out any) {
	h.t.Helper()
	var b bytes.Buffer
	if raw, ok := body.([]byte); ok {
		b.Write(raw)
	} else if body != nil {
		json.NewEncoder(&b).Encode(body)
	}
	req, _ := http.NewRequest(method, h.url+path, &b)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e map[string]any
		json.NewDecoder(resp.Body).Decode(&e)
		h.t.Fatalf("%s %s: %d %v", method, path, resp.StatusCode, e)
	}
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
}

// add runs the setup guide's first steps for a device and pairs its app.
func (h *blankHub) add(name, osName string, pair map[string]any) (string, string) {
	h.t.Helper()
	var d db.Device
	h.call("", "POST", "/api/onboarding/devices", map[string]string{"name": name, "os": osName}, &d)
	var rec struct {
		Profiles []profiles.Profile `json:"profiles"`
	}
	h.call("", "GET", "/api/devices/"+d.ID+"/recommended-apps?layouts=retroarch", nil, &rec)
	h.call("", "PUT", "/api/devices/"+d.ID+"/apps", map[string]any{"profiles": rec.Profiles}, nil)
	var code struct{ Code string }
	h.call("", "POST", "/api/devices/"+d.ID+"/companion/code", nil, &code)
	pair["code"] = code.Code
	var p struct{ Token string }
	h.call("", "POST", "/api/companion/pair", pair, &p)
	return d.ID, p.Token
}

func (h *blankHub) send(token, rel string, data []byte) {
	h.t.Helper()
	h.call(token, "PUT", "/api/companion/file?path="+url.QueryEscape(rel), data, nil)
}

func (h *blankHub) on(device string, systems ...string) {
	h.t.Helper()
	for _, s := range systems {
		h.call("", "PUT", "/api/subscriptions", map[string]any{"device_id": device, "system_id": s, "sync_battery": true, "sync_states": true, "mode": "include"}, nil)
	}
}

func (h *blankHub) waitFor(what string, ok func() bool) {
	h.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	h.t.Fatalf("timed out waiting for %s", what)
}

func (h *blankHub) has(token, rel string) bool {
	var l struct {
		Files []struct {
			RelPath string `json:"rel_path"`
		}
	}
	h.call(token, "GET", "/api/companion/files", nil, &l)
	for _, f := range l.Files {
		if f.RelPath == rel {
			return true
		}
	}
	return false
}

type importView struct {
	Received int
	Games    int
	Choosing bool
	Asks     []importAsk
	Unknown  []importUnknown `json:"unknown_folders"`
}

func save(seed string, size int) []byte {
	return append([]byte(seed), bytes.Repeat([]byte{0x5a}, size-len(seed))...)
}

// Everything from an empty SaveHub to a save arriving on a second device,
// with no Syncthing and nothing registered by hand.
func TestBlankSlateDirectSync(t *testing.T) {
	h := newBlankHub(t, nil)
	odin, tok := h.add("Odin", "android", map[string]any{"sync_mode": "direct"})
	h.send(tok, "saves/mGBA/Metroid Fusion.srm", save("fusion", 32768))
	h.send(tok, "saves/gpSP/Golden Sun.srm", save("sun", 65536)) // not among the default cores
	h.send(tok, "saves/Gambatte/Pokemon Crystal.srm", save("crystal", 32768))
	var im importView
	h.call("", "GET", "/api/devices/"+odin+"/import", nil, &im)
	if im.Received != 3 || !im.Choosing || len(im.Asks) != 0 {
		t.Fatalf("before choosing systems: %+v", im)
	}

	h.on(odin, "gba", "gb", "gbc")
	h.waitFor("the library", func() bool {
		h.call("", "GET", "/api/devices/"+odin+"/import", nil, &im)
		return im.Games == 2 && len(im.Asks) == 1
	})
	if a := im.Asks[0]; a.Folder != "Gambatte" || len(a.Systems) != 2 || a.Stems[0] != "Pokemon Crystal" || im.Choosing {
		t.Fatalf("question: %+v", im)
	}
	if _, err := os.Stat(filepath.Join(h.cfg.VaultDir(), "gba", "Metroid Fusion.srm")); err != nil {
		t.Fatalf("no library folder: %v", err)
	}
	h.call("", "POST", "/api/games/bulk", map[string]any{"games": []map[string]string{{"system_id": "gbc", "stem": "Pokemon Crystal"}}}, nil)
	h.waitFor("the answer to apply", func() bool {
		h.call("", "GET", "/api/devices/"+odin+"/import", nil, &im)
		return im.Games == 3 && len(im.Asks) == 0
	})

	// slot, over Direct Sync: GBA like RetroArch, Game Boy Color its own way.
	rg, tok2 := h.add("RG35XXH", "slot", map[string]any{"sync_mode": "direct", "os": "linux"})
	h.on(rg, "gba", "gb", "gbc")
	h.waitFor("saves on slot", func() bool {
		return h.has(tok2, "saves/mGBA/Metroid Fusion.srm") && h.has(tok2, "saves/GBC/Pokemon Crystal.sav")
	})
	h.send(tok2, "saves/GB/Tetris.sav", save("tetris", 8192))
	h.send(tok2, "states/GB/Gambatte/Tetris/20261228.state", save("state", 4096))
	h.waitFor("slot's save on the first device", func() bool { return h.has(tok, "saves/Gambatte/Tetris.srm") })
	h.call("", "GET", "/api/devices/"+rg+"/import", nil, &im)
	if len(im.Asks) != 0 || len(im.Unknown) != 0 {
		t.Fatalf("slot's own states need no setup: %+v", im)
	}
}

// Pairing an app that syncs through Syncthing connects the device by itself.
func TestPairOverSyncthingConnects(t *testing.T) {
	const peer = "THOR222-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG"
	fake := &fakeSyncthing{hubID: "HUB1111-AAAAAAA-BBBBBBB-CCCCCCC-DDDDDDD-EEEEEEE-FFFFFFF-GGGGGGG",
		devices: map[string]string{}, pending: map[string]string{}, folders: map[string]map[string]any{}, remote: map[string]string{}}
	stSrv := httptest.NewServer(fake)
	defer stSrv.Close()
	migrate.SetHubPathOverride("/config")
	t.Cleanup(func() { migrate.SetHubPathOverride("") })
	h := newBlankHub(t, syncthing.New(stSrv.URL, "k"))
	_, tok := h.add("RG35XXH", "slot", map[string]any{"sync_mode": "syncthing", "os": "linux", "syncthing_device_id": peer})
	var plan struct {
		Folders []struct{ Role string }
	}
	h.call(tok, "GET", "/api/companion/plan", nil, &plan)
	if fake.devices[peer] != "RG35XXH" || len(plan.Folders) != 2 || len(fake.folders) != 2 {
		t.Fatalf("devices %v, plan %+v, folders %v", fake.devices, plan, fake.folders)
	}
}
