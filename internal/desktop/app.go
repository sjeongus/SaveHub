package desktop

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"savehub/internal/syncthing"
)

// App runs Syncthing (when bundled) and the SaveHub server for the tray.
type App struct {
	S       Settings
	BinDir  string             // folder with savehub-server.exe and syncthing.exe
	Log     *slog.Logger
	OnState func(State)        // called whenever the state changes
	OnReady func(first bool)   // SaveHub answered for the first time (first = first run ever)

	mu        sync.Mutex
	state     State
	cancel    context.CancelFunc
	syncthing *Proc
	server    *Proc
	st        *syncthing.Client
}

// State is shown in the tray menu.
type State struct {
	Syncthing string // "", "starting", "running", or a problem
	Server    string
	Ready     bool
}

// Summary is a one-line status.
func (s State) Summary() string {
	switch {
	case s.Ready:
		return "SaveHub is running"
	case s.Syncthing != "" && s.Syncthing != "running":
		return "Syncthing: " + s.Syncthing
	case s.Server != "" && s.Server != "running":
		return "SaveHub: " + s.Server
	}
	return "Starting…"
}

func (a *App) set(f func(*State)) {
	a.mu.Lock()
	f(&a.state)
	s := a.state
	a.mu.Unlock()
	if a.OnState != nil {
		a.OnState(s)
	}
}

// Start launches everything in the background.
func (a *App) Start() error {
	s := &a.S
	for _, d := range []string{s.LibraryDir, s.DevicesDir, AppDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	s.Port = FreePort(s.Port)
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel

	url, key, path := s.SyncthingURL, s.SyncthingAPIKey, s.SyncthingPath
	if s.Mode == ModeBundled {
		if s.APIKey == "" {
			s.APIKey = NewAPIKey()
		}
		s.GUIPort = FreePort(s.GUIPort)
		url, key, path = fmt.Sprintf("http://127.0.0.1:%d", s.GUIPort), s.APIKey, filepath.ToSlash(s.DevicesDir)
		a.syncthing = &Proc{
			Name: "Syncthing",
			Path: filepath.Join(a.BinDir, "syncthing.exe"),
			Args: []string{"serve", "--home=" + SyncthingHome(), "--no-browser", "--gui-address=127.0.0.1:" + strconv.Itoa(s.GUIPort), "--gui-apikey=" + s.APIKey},
			Env:  []string{"STNODEFAULTFOLDER=1", "STNORESTART=1"},
			Log:  filepath.Join(LogDir(), "syncthing.log"),
		}
		a.set(func(st *State) { st.Syncthing = "starting" })
		go a.syncthing.Run(ctx, func(m string) { a.set(func(st *State) { st.Syncthing = m }) })
	}
	if err := s.Save(); err != nil {
		a.Log.Warn("save settings", "err", err)
	}
	a.st = syncthing.New(url, key)

	a.server = &Proc{
		Name: "SaveHub",
		Path: filepath.Join(a.BinDir, "savehub-server.exe"),
		Args: []string{"serve"},
		// The web UI can change the port: pick it up on every (re)start.
		Prepare: func(p *Proc) {
			if fresh, err := Load(); err == nil && fresh.Port != s.Port {
				s.Port = fresh.Port
			}
			p.Env[0] = "PORT=" + strconv.Itoa(s.Port)
		},
		Env: []string{
			"PORT=" + strconv.Itoa(s.Port),
			"SAVEHUB_SETTINGS=" + SettingsPath(),
			"DB_PATH=" + filepath.Join(AppDir(), "savehub.db"),
			"COVERS_DIR=" + filepath.Join(AppDir(), "covers"),
			"DATA_DIR=" + s.LibraryDir,
			"DEVICES_DIR=" + s.DevicesDir,
			"SYNCTHING_URL=" + url,
			"SYNCTHING_API_KEY=" + key,
			"SYNCTHING_DEVICES_PATH=" + path,
		},
		Log: filepath.Join(LogDir(), "savehub.log"),
	}
	go func() {
		if s.Mode == ModeBundled {
			if err := WaitReady(ctx, a.st, 90*time.Second); err != nil {
				a.Log.Error("syncthing did not start", "err", err)
			} else if !s.Configured {
				if err := ConfigureBundled(ctx, a.st); err != nil {
					a.Log.Warn("configure syncthing", "err", err)
				} else {
					s.Configured = true
					s.Save()
				}
			}
		}
		a.set(func(st *State) { st.Server = "starting" })
		go a.server.Run(ctx, func(m string) {
			a.set(func(st *State) {
				st.Server = m
				if m != "running" {
					st.Ready = false
				}
			})
			if m == "running" {
				go a.waitServer(ctx)
			}
		})
	}()
	return nil
}

// waitServer marks the app ready once the web UI answers.
func (a *App) waitServer(ctx context.Context) {
	c := &http.Client{Timeout: 2 * time.Second}
	for i := 0; i < 120 && ctx.Err() == nil; i++ {
		resp, err := c.Get(a.S.URL() + "/api/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				a.set(func(st *State) { st.Ready = true })
				first := !a.S.Welcomed
				if first {
					a.S.Welcomed = true
					a.S.Save()
				}
				if a.OnReady != nil {
					a.OnReady(first)
				}
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// Stop shuts Syncthing down cleanly, then stops the server.
func (a *App) Stop() {
	if a.syncthing != nil && a.st != nil {
		a.syncthing.NoRestart()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		a.st.Send(ctx, "POST", "/rest/system/shutdown", nil)
		cancel()
		a.syncthing.Wait(8 * time.Second)
	}
	if a.cancel != nil {
		a.cancel()
	}
	if a.server != nil {
		a.server.Wait(5 * time.Second)
	}
}
