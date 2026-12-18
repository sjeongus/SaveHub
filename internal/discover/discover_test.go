package discover

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"savehub/internal/db"
)

func write(t *testing.T, p string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	devs := filepath.Join(dir, "devices")
	// Steam Deck: RetroArch layout, mGBA (gba primary), Gambatte (gb/gbc), a frontend
	// that keeps "X.gba.sav" plus states next to saves.
	for _, f := range []string{
		"deck/saves/mGBA/Metroid Fusion.srm", "deck/states/mGBA/Metroid Fusion.state1",
		"deck/saves/Gambatte/Pokemon Crystal Clear.srm", "deck/saves/Gambatte/Pokemon Crystal Clear.rtc",
		"deck/saves/GBA/Fire Emblem (USA).gba.sav", "deck/saves/GBA/Fire Emblem (USA).state1",
		"deck/saves/Snes9x/Chrono Trigger.srm",
		// Miyoo: OnionOS layout, same games under other names.
		"miyoo/Saves/CurrentProfile/saves/gpSP/Metroid Fusion (USA, Australia).srm",
		"miyoo/Saves/CurrentProfile/saves/Snes9x/Chrono Trigger (U) [!].srm",
		"miyoo/Saves/CurrentProfile/saves/Mystery Core/thing.srm",
	} {
		write(t, filepath.Join(devs, filepath.FromSlash(f)))
	}
	ctx := context.Background()
	store, err := db.Open(filepath.Join(dir, "savehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"deck", "miyoo"} {
		if err := db.UpsertDevice(ctx, store.DB, db.Device{ID: id, DisplayName: id, RootPath: id}); err != nil {
			t.Fatal(err)
		}
	}

	rep, err := Run(ctx, store, devs, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Devices[0].Layout != "retroarch" || rep.Devices[1].Layout != "onion" {
		t.Fatalf("layouts: %s %s", rep.Devices[0].Layout, rep.Devices[1].Layout)
	}
	if len(rep.Devices[1].Unknown) != 1 {
		t.Fatalf("unknown core folder not reported: %+v", rep.Devices[1].Unknown)
	}
	games := map[string]Game{}
	for _, g := range rep.Games {
		games[g.System+"|"+g.Canonical] = g
	}
	if g, ok := games["snes|Chrono Trigger"]; !ok || len(g.Aliases) != 1 || len(g.Devices) != 2 {
		t.Fatalf("chrono trigger grouping: %+v", games)
	}
	if _, ok := games["gba|Fire Emblem (USA)"]; !ok {
		t.Fatalf("ROM extension not stripped from canonical name: %+v", games)
	}
	if _, ok := games["gba|Metroid Fusion"]; !ok {
		t.Fatalf("mGBA game should default to gba and group with gpSP's copy: %+v", games)
	}
	if len(rep.NeedsSystem) != 1 || rep.NeedsSystem[0].Stem != "Pokemon Crystal Clear" {
		t.Fatalf("gambatte game must need a system: %+v", rep.NeedsSystem)
	}

	// Apply registers everything; states kept next to saves are mapped.
	if _, err := Run(ctx, store, devs, Options{Apply: true, Subscribe: true, Assume: map[string]string{"gambatte": "gbc"}}); err != nil {
		t.Fatal(err)
	}
	ads, _ := db.AdaptersForDevice(ctx, store.DB, "deck")
	found := false
	for _, a := range ads {
		if a.CoreName == "dir_gba" && a.StateTemplate == "saves/GBA/{stem}.state{slot}" && a.BatteryExt == ".sav" {
			found = true
		}
		if a.CoreName == "gambatte" && a.Companions != "rtc=saves/Gambatte/{stem}.rtc" {
			t.Fatalf("gambatte companion: %q", a.Companions)
		}
	}
	if !found {
		t.Fatalf("GBA folder adapter wrong: %+v", ads)
	}
	if g, err := db.ResolveStem(ctx, store.DB, "gba", "Fire Emblem (USA).gba"); err != nil || g.CanonicalStem != "Fire Emblem (USA)" {
		t.Fatalf("stem with ROM extension should resolve: %+v %v", g, err)
	}
	if _, err := db.ResolveStem(ctx, store.DB, "gbc", "Pokemon Crystal Clear"); err != nil {
		t.Fatal("assumed gbc game not registered")
	}
	subs, _ := db.ListSubscriptions(ctx, store.DB, "miyoo")
	if len(subs) != 2 { // gba + snes
		t.Fatalf("miyoo subscriptions: %+v", subs)
	}
	// Idempotent: a second run proposes nothing new.
	rep2, _ := Run(ctx, store, devs, Options{})
	if len(rep2.Games) != 0 || len(rep2.NeedsSystem) != 0 {
		t.Fatalf("second run not idempotent: %+v %+v", rep2.Games, rep2.NeedsSystem)
	}
}

func TestDiscoverAppProfiles(t *testing.T) {
	dir := t.TempDir()
	devs := filepath.Join(dir, "devices")
	for _, f := range []string{
		"thor/retroarch/saves/mGBA/Metroid Fusion.srm",
		"thor/retroarch/states/mGBA/Metroid Fusion.state1",
		"thor/pokedaisy/saves/Pokemon Emerald.sav",
		"thor/pokedaisy/saves/pokedaisy-backups/Pokemon Emerald.backup-20261201-101500.sav",
		"thor/pokedaisy/states/1F1C08FB/ss1",
	} {
		write(t, filepath.Join(devs, filepath.FromSlash(f)))
	}
	ctx := context.Background()
	store, _ := db.Open(filepath.Join(dir, "savehub.db"))
	defer store.Close()
	store.Migrate(ctx)
	db.UpsertDevice(ctx, store.DB, db.Device{ID: "thor", DisplayName: "thor", RootPath: "thor", Folders: []db.DeviceFolder{
		{FolderID: "a", SubPath: "retroarch/saves"}, {FolderID: "b", SubPath: "retroarch/states"},
		{FolderID: "c", SubPath: "pokedaisy/saves"}, {FolderID: "d", SubPath: "pokedaisy/states"}}})
	rep, err := Run(ctx, store, devs, Options{Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if l := rep.Devices[0].Layout; !strings.Contains(l, "retroarch/retroarch") || !strings.Contains(l, "pokedaisy/pokedaisy") {
		t.Fatalf("layout %q", l)
	}
	ads, _ := db.AdaptersForDevice(ctx, store.DB, "thor")
	var pd, ra bool
	for _, a := range ads {
		if a.CoreName == "pokedaisy" && a.SystemID == "gba" && a.BatteryTemplate == "pokedaisy/saves/{stem}{ext}" &&
			a.StateTemplate == "pokedaisy/states/{crc32}/ss{slotn}" && a.BatteryExt == ".sav" {
			pd = true
		}
		if a.CoreName == "mgba" && a.BatteryTemplate == "retroarch/saves/mGBA/{stem}{ext}" {
			ra = true
		}
	}
	if !pd || !ra {
		t.Fatalf("both apps should be detected: %+v", ads)
	}
	for _, d := range rep.Devices[0].Unknown {
		if strings.Contains(d, "pokedaisy-backups") {
			t.Fatal("pokedaisy-backups must not be reported")
		}
	}
}
