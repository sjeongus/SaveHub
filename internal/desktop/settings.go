// Package desktop runs SaveHub as a Windows desktop app: it keeps the
// installer's settings, runs the bundled Syncthing (or connects to the
// user's own) and supervises the SaveHub server.
package desktop

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Modes for Syncthing.
const (
	ModeBundled  = "bundled"  // SaveHub runs its own copy of Syncthing
	ModeExternal = "external" // the user's Syncthing, on this PC or elsewhere
)

// Settings are written by the installer and updated by the tray app.
type Settings struct {
	Mode       string
	LibraryDir string // DATA_DIR: save history and vault
	DevicesDir string // DEVICES_DIR: the folders devices sync with
	Port       int    // SaveHub web UI

	// Bundled Syncthing.
	GUIPort    int
	APIKey     string
	Configured bool // first-run Syncthing setup done

	// External Syncthing.
	SyncthingURL    string
	SyncthingAPIKey string
	SyncthingPath   string // DevicesDir as that Syncthing sees it

	Welcomed bool // the browser was opened on the first run

	extra map[string]string // unknown keys, kept as they are
}

// AppDir is %LOCALAPPDATA%\SaveHub: settings, database, logs, bundled Syncthing's config.
func AppDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	return filepath.Join(base, "SaveHub")
}

// SettingsPath is the settings file the installer writes.
func SettingsPath() string { return filepath.Join(AppDir(), "settings.ini") }

// Defaults for a fresh install (the installer normally writes these).
func Defaults() Settings {
	// Next to the program, like the installer's defaults.
	root := filepath.Join(AppDir(), "Data")
	if exe, err := os.Executable(); err == nil {
		root = filepath.Dir(exe)
	}
	return Settings{Mode: ModeBundled, LibraryDir: filepath.Join(root, "Library"), DevicesDir: filepath.Join(root, "Devices"), Port: 8080, GUIPort: 8384}
}

// Load reads the settings file; missing keys keep their defaults.
func Load() (Settings, error) {
	s := Defaults()
	s.extra = map[string]string{}
	f, err := os.Open(SettingsPath())
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "mode":
			s.Mode = v
		case "library_dir":
			s.LibraryDir = v
		case "devices_dir":
			s.DevicesDir = v
		case "port":
			s.Port = atoi(v, s.Port)
		case "gui_port":
			s.GUIPort = atoi(v, s.GUIPort)
		case "api_key":
			s.APIKey = v
		case "configured":
			s.Configured = v == "1" || v == "true"
		case "syncthing_url":
			s.SyncthingURL = strings.TrimRight(v, "/")
		case "syncthing_api_key":
			s.SyncthingAPIKey = v
		case "syncthing_path":
			s.SyncthingPath = v
		case "welcomed":
			s.Welcomed = v == "1" || v == "true"
		default:
			s.extra[k] = v
		}
	}
	if s.Mode != ModeExternal {
		s.Mode = ModeBundled
	}
	return s, sc.Err()
}

// Save writes the settings file.
func (s Settings) Save() error {
	if err := os.MkdirAll(AppDir(), 0o755); err != nil {
		return err
	}
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	var sb strings.Builder
	sb.WriteString("[SaveHub]\r\n")
	w := func(k, v string) { fmt.Fprintf(&sb, "%s=%s\r\n", k, v) }
	w("mode", s.Mode)
	w("library_dir", s.LibraryDir)
	w("devices_dir", s.DevicesDir)
	w("port", strconv.Itoa(s.Port))
	w("gui_port", strconv.Itoa(s.GUIPort))
	w("api_key", s.APIKey)
	w("configured", b(s.Configured))
	w("syncthing_url", s.SyncthingURL)
	w("syncthing_api_key", s.SyncthingAPIKey)
	w("syncthing_path", s.SyncthingPath)
	w("welcomed", b(s.Welcomed))
	keys := make([]string, 0, len(s.extra))
	for k := range s.extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		w(k, s.extra[k])
	}
	tmp := SettingsPath() + ".tmp"
	if err := os.WriteFile(tmp, []byte(sb.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, SettingsPath())
}

// URL is where the SaveHub web UI is served locally.
func (s Settings) URL() string { return fmt.Sprintf("http://localhost:%d", s.Port) }

// SyncthingGUI is the Syncthing web UI to open from the tray.
func (s Settings) SyncthingGUI() string {
	if s.Mode == ModeExternal {
		return s.SyncthingURL
	}
	return fmt.Sprintf("http://127.0.0.1:%d", s.GUIPort)
}

func atoi(v string, def int) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return def
}
