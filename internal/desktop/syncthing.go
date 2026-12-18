package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"savehub/internal/migrate"
	"savehub/internal/syncthing"
)

// NewAPIKey makes a random Syncthing API key.
func NewAPIKey() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// FreePort returns want if nothing listens on it locally, else the next free port.
func FreePort(want int) int {
	for p := want; p < want+50; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			l.Close()
			return p
		}
	}
	return want
}

// SyncthingHome is the bundled Syncthing's config and database folder.
func SyncthingHome() string { return filepath.Join(AppDir(), "syncthing") }

// LocalSyncthing finds a Syncthing already set up on this PC for this user and
// returns its GUI URL and API key ("" when none is found).
func LocalSyncthing() (url, apiKey, configPath string) {
	var cands []string
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		cands = append(cands, filepath.Join(la, "Syncthing", "config.xml"))
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		cands = append(cands, filepath.Join(ad, "SyncTrayzor", "syncthing", "config.xml"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		cands = append(cands, filepath.Join(h, ".config", "syncthing", "config.xml"), filepath.Join(h, ".local", "state", "syncthing", "config.xml"))
	}
	for _, c := range cands {
		u, k, err := ReadSyncthingConfig(c)
		if err == nil && k != "" {
			return u, k, c
		}
	}
	return "", "", ""
}

// ReadSyncthingConfig reads the GUI address and API key from a config.xml.
func ReadSyncthingConfig(path string) (url, apiKey string, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var cfg struct {
		GUI struct {
			TLS     bool   `xml:"tls,attr"`
			Address string `xml:"address"`
			APIKey  string `xml:"apikey"`
		} `xml:"gui"`
	}
	if err := xml.Unmarshal(b, &cfg); err != nil {
		return "", "", err
	}
	addr := cfg.GUI.Address
	if addr == "" {
		addr = "127.0.0.1:8384"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", "", err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	scheme := "http"
	if cfg.GUI.TLS {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(host, port)), cfg.GUI.APIKey, nil
}

// CheckResult is what the installer shows after testing a Syncthing connection.
type CheckResult struct {
	OK            bool   `json:"ok"`
	Message       string `json:"message"`
	DeviceID      string `json:"device_id,omitempty"`
	SyncthingPath string `json:"syncthing_path,omitempty"` // devicesDir as Syncthing sees it
}

// Check makes sure SaveHub can drive a Syncthing: the URL and API key work,
// and devicesDir (as seen from this PC) is a folder that Syncthing can see too.
// serverPath is the user's hint for how Syncthing sees it ("" = find it).
func Check(ctx context.Context, url, apiKey, devicesDir, serverPath string) CheckResult {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if url == "" || apiKey == "" {
		return CheckResult{Message: "Enter the Syncthing address and API key."}
	}
	if !strings.Contains(url, "://") {
		url = "http://" + url
	}
	st := syncthing.New(strings.TrimRight(url, "/"), apiKey)
	if err := st.Ping(ctx); err != nil {
		msg := "Couldn't reach Syncthing at " + url + ". Check the address, and that Syncthing is running and its web page is reachable from this PC."
		if strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "401") {
			msg = "Syncthing answered, but refused the API key. Copy it again from Syncthing → Actions → Settings → General → API Key."
		}
		return CheckResult{Message: msg}
	}
	id, _ := st.MyID(ctx)
	if devicesDir == "" {
		return CheckResult{Message: "Choose the folder for synced device files."}
	}
	if err := os.MkdirAll(devicesDir, 0o755); err != nil {
		return CheckResult{Message: "Can't create " + devicesDir + ": " + err.Error()}
	}
	var extra []string
	if serverPath != "" {
		extra = append(extra, filepath.ToSlash(strings.TrimRight(serverPath, `/\`)))
	}
	extra = append(extra, filepath.ToSlash(devicesDir)) // same machine
	pfx, ok := migrate.ProbeHubPath(ctx, st, devicesDir, extra...)
	if !ok {
		return CheckResult{DeviceID: id, Message: "Connected, but that Syncthing can't see " + devicesDir + ". Pick a folder it also uses (for example a network share of the Syncthing server's folder), and enter where that folder is on the Syncthing server."}
	}
	return CheckResult{OK: true, DeviceID: id, SyncthingPath: pfx, Message: "Connected. SaveHub can manage this Syncthing."}
}

// ConfigureBundled does the one-time setup of SaveHub's own Syncthing.
func ConfigureBundled(ctx context.Context, st *syncthing.Client) error {
	id, err := st.MyID(ctx)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	name := "SaveHub"
	if host != "" {
		name = "SaveHub (" + host + ")"
	}
	if err := st.Send(ctx, "PATCH", "/rest/config/devices/"+id, map[string]any{"name": name}); err != nil {
		return err
	}
	return st.Send(ctx, "PATCH", "/rest/config/options", map[string]any{"startBrowser": false})
}

// WaitReady polls Syncthing until it answers.
func WaitReady(ctx context.Context, st *syncthing.Client, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := st.Ping(pctx)
		cancel()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.New("stopped")
		case <-time.After(500 * time.Millisecond):
		}
	}
}
