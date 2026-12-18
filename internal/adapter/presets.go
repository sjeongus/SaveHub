package adapter

import (
	"fmt"
	"sort"
	"strings"

	"savehub/internal/db"
)

// Preset describes a well-known frontend layout. Templates use {coredir}, which
// is substituted with the core's directory name when the preset is applied.
type Preset struct {
	Name        string
	Description string
	Battery     string
	State       string
	Thumb       string
}

// Presets are relative to the root of the device's Syncthing folder. Point the
// device folder at the directory shown in the description.
var Presets = map[string]Preset{
	"retroarch": {
		Name:        "retroarch",
		Description: "RetroArch (desktop / Steam Deck / Android) with 'Sort saves/states by core' enabled; folder = RetroArch base dir",
		Battery:     "saves/{coredir}/{stem}{ext}",
		State:       "states/{coredir}/{stem}.state{slot}",
		Thumb:       "states/{coredir}/{stem}.state{slot}.png",
	},
	"retroarch-flat": {
		Name:        "retroarch-flat",
		Description: "RetroArch without sorting by core; folder = RetroArch base dir",
		Battery:     "saves/{stem}{ext}",
		State:       "states/{stem}.state{slot}",
		Thumb:       "states/{stem}.state{slot}.png",
	},
	"onion": {
		Name:        "onion",
		Description: "OnionOS (Miyoo Mini / Mini Plus); folder = SD card root (/mnt/SDCARD)",
		Battery:     "Saves/CurrentProfile/saves/{coredir}/{stem}{ext}",
		State:       "Saves/CurrentProfile/states/{coredir}/{stem}.state{slot}",
		Thumb:       "Saves/CurrentProfile/states/{coredir}/{stem}.state{slot}.png",
	},
	"pokedaisy": {
		Name:        "pokedaisy",
		Description: "Pokedaisy (Android/desktop Pokemon-focused GB/GBC/GBA/DS player); folder = the directory holding its saves/ and states/ (set Pokedaisy's saves and states folders to shared storage)",
		Battery:     "saves/{stem}{ext}",
		State:       "states/{crc32}/ss{slotn}",
		Thumb:       "states/{crc32}/ss{slotn}.png",
	},
	"muos": {
		Name:        "muos",
		Description: "muOS (Anbernic RG35XX family etc.); folder = /mnt/mmc (or /mnt/sdcard)",
		Battery:     "MUOS/save/file/{coredir}/{stem}{ext}",
		State:       "MUOS/save/state/{coredir}/{stem}.state{slot}",
		Thumb:       "MUOS/save/state/{coredir}/{stem}.state{slot}.png",
	},
}

// PresetNames lists presets in stable order.
func PresetNames() []string {
	var n []string
	for k := range Presets {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// FromPreset builds an adapter from a preset. coreDir is the on-disk directory
// name RetroArch uses for the core (e.g. "gpSP", "mGBA"); it defaults to coreName.
func FromPreset(preset, deviceID, systemID, coreName, coreDir, ext string) (db.Adapter, error) {
	p, ok := Presets[preset]
	if !ok {
		return db.Adapter{}, fmt.Errorf("unknown preset %q (have: %s)", preset, strings.Join(PresetNames(), ", "))
	}
	if coreDir == "" {
		coreDir = coreName
	}
	if ext == "" {
		ext = ".srm"
	}
	sub := func(s string) string { return strings.ReplaceAll(s, "{coredir}", coreDir) }
	return db.Adapter{
		DeviceID:           deviceID,
		SystemID:           systemID,
		CoreName:           coreName,
		BatteryTemplate:    sub(p.Battery),
		StateTemplate:      sub(p.State),
		StateThumbTemplate: sub(p.Thumb),
		BatteryExt:         ext,
	}, nil
}
