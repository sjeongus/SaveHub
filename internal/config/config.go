// Package config loads SaveHub settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every runtime setting. All values come from the environment.
type Config struct {
	Port       int
	DBPath     string
	DataDir    string
	DevicesDir string
	// SyncthingDevicesPath is DEVICES_DIR as the hub Syncthing sees it ("" = detect).
	SyncthingDevicesPath string
	CoversDir            string
	SyncthingURL         string
	SyncthingAPIKey      string
	Debounce             time.Duration
	DryRun               bool
	AutoCreateGames      bool
	RescanInterval       time.Duration
}

// HistoryDir is the immutable content-addressed snapshot store.
func (c Config) HistoryDir() string { return c.DataDir + "/history" }

// VaultDir is the optional materialized view of active saves.
func (c Config) VaultDir() string { return c.DataDir + "/vault" }

// Load reads the environment. requireSyncthing enforces SYNCTHING_URL and
// SYNCTHING_API_KEY (needed by `serve`, not by offline CLI commands).
func Load(requireSyncthing bool) (Config, error) {
	c := Config{
		Port:                 envInt("PORT", 8080),
		DBPath:               env("DB_PATH", "/config/savehub.db"),
		DataDir:              strings.TrimRight(env("DATA_DIR", "/data"), "/\\"),
		DevicesDir:           strings.TrimRight(env("DEVICES_DIR", "/devices"), "/\\"),
		SyncthingDevicesPath: strings.TrimRight(os.Getenv("SYNCTHING_DEVICES_PATH"), "/"),
		CoversDir:            strings.TrimRight(env("COVERS_DIR", "/config/covers"), "/\\"),
		SyncthingURL:         strings.TrimRight(os.Getenv("SYNCTHING_URL"), "/"),
		SyncthingAPIKey:      os.Getenv("SYNCTHING_API_KEY"),
		Debounce:             time.Duration(envInt("DEBOUNCE_SECONDS", 15)) * time.Second,
		DryRun:               envBool("DRY_RUN", false),
		AutoCreateGames:      envBool("AUTO_CREATE_GAMES", false),
		RescanInterval:       time.Duration(envInt("RESCAN_INTERVAL_MINUTES", 10)) * time.Minute,
	}
	if requireSyncthing {
		if c.SyncthingURL == "" {
			return c, fmt.Errorf("SYNCTHING_URL is required")
		}
		if c.SyncthingAPIKey == "" {
			return c, fmt.Errorf("SYNCTHING_API_KEY is required")
		}
	}
	return c, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := os.Getenv(k); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}
