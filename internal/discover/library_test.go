package discover

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"savehub/internal/db"
	"savehub/internal/profiles"
)

func libraryStore(t *testing.T, ps []profiles.Profile, files ...string) (*db.Store, string) {
	t.Helper()
	dir := t.TempDir()
	devs := filepath.Join(dir, "devices")
	for _, f := range files {
		write(t, filepath.Join(devs, "odin", filepath.FromSlash(f)))
	}
	ctx := context.Background()
	store, err := db.Open(filepath.Join(dir, "savehub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertDevice(ctx, store.DB, db.Device{ID: "odin", DisplayName: "Odin", RootPath: "odin"}); err != nil {
		t.Fatal(err)
	}
	if err := profiles.Save(ctx, store, "odin", ps); err != nil {
		t.Fatal(err)
	}
	db.SetAutoSetup(ctx, store.DB, "odin", true)
	return store, devs
}

func turnOn(t *testing.T, store *db.Store, systems ...string) {
	t.Helper()
	for _, s := range systems {
		if err := db.SetSubscription(context.Background(), store.DB, db.Subscription{DeviceID: "odin", SystemID: s, SyncBattery: true, SyncStates: true, Mode: "include"}); err != nil {
			t.Fatal(err)
		}
	}
}

func gameList(t *testing.T, store *db.Store) string {
	t.Helper()
	gs, err := db.ListGames(context.Background(), store.DB)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, g := range gs {
		out = append(out, g.SystemID+":"+g.CanonicalStem)
	}
	sort.Strings(out)
	return strings.Join(out, "|")
}

var retroarch = []profiles.Profile{{Layout: "retroarch", Cores: profiles.DefaultCores()}}

func TestImportRegistersOnlySyncedSystems(t *testing.T) {
	ctx := context.Background()
	store, devs := libraryStore(t, retroarch,
		"saves/mGBA/Metroid Fusion.srm", "saves/Snes9x/Chrono Trigger.srm", "saves/Gambatte/Pokemon Crystal.srm",
		"saves/mGBA/ゼルダの伝説.srm", "saves/Snes9x/Zelda (USA).srm", "saves/Snes9x/Zelda (Europe).srm")
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || gameList(t, store) != "" {
		t.Fatalf("nothing is on yet, so nothing may be added: %v %v %s", changed, err, gameList(t, store))
	}
	turnOn(t, store, "gba", "gb", "gbc", "snes")
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || !changed {
		t.Fatalf("import: %v %v", changed, err)
	}
	// Gambatte serves gb and gbc, so its game waits for an answer. The two
	// Zeldas sit side by side: two games, never one with two saves.
	want := "gba:Metroid Fusion|gba:ゼルダの伝説|snes:Chrono Trigger|snes:Zelda (Europe)|snes:Zelda (USA)"
	if got := gameList(t, store); got != want {
		t.Fatalf("games\n got %s\nwant %s", got, want)
	}
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || changed {
		t.Fatalf("a second import must find nothing new: %v %v", changed, err)
	}
	// A name the user linked by hand stays linked.
	if err := db.AddAlias(ctx, store.DB, "snes", "CT", mustGame(t, store, "snes", "Chrono Trigger")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(devs, "odin", "saves", "Snes9x", "CT.srm"))
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || changed {
		t.Fatalf("an alias is already known: %v %v %s", changed, err, gameList(t, store))
	}
}

func mustGame(t *testing.T, store *db.Store, sys, stem string) string {
	t.Helper()
	g, err := db.ResolveStem(context.Background(), store.DB, sys, stem)
	if err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func TestImportFollowsRealFolders(t *testing.T) {
	ctx := context.Background()
	store, devs := libraryStore(t, retroarch,
		"saves/gpSP/Metroid Fusion.sav", "saves/gpSP/Metroid Fusion.state1", "saves/Snes9x/Chrono Trigger.sav", "saves/Handy/Chip.srm")
	turnOn(t, store, "gba", "snes")
	if _, err := Import(ctx, store, devs, "odin"); err != nil {
		t.Fatal(err)
	}
	if got := gameList(t, store); got != "gba:Metroid Fusion|lynx:Chip|snes:Chrono Trigger" {
		t.Fatalf("games: %s", got)
	}
	ps, _ := profiles.Load(ctx, store.DB, "odin")
	at := map[string]int{}
	for i, c := range ps[0].Cores {
		at[c.Core] = i
	}
	if g := ps[0].Cores[at["gpsp"]]; len(ps) != 1 || at["gpsp"] > at["mgba"] || g.Ext != ".sav" || !g.StatesWithSaves {
		t.Fatalf("the core in use should lead: %+v", ps)
	}
	// Edited by hand: SaveHub leaves the folders alone.
	db.SetAutoSetup(ctx, store.DB, "odin", false)
	write(t, filepath.Join(devs, "odin", "saves", "Beetle VB", "Wario Land.srm"))
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || changed {
		t.Fatalf("hand-made configuration changed: %v %v", changed, err)
	}
}

func TestImportUnsortedRetroArch(t *testing.T) {
	ctx := context.Background()
	store, devs := libraryStore(t, retroarch, "saves/Metroid Fusion.srm", "states/Metroid Fusion.state")
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	ps, _ := profiles.Load(ctx, store.DB, "odin")
	if len(ps) != 1 || ps[0].Layout != "retroarch-flat" || ps[0].RootID != "retroarch" || len(ps[0].Cores[0].Systems) < 10 {
		t.Fatalf("layout: %+v", ps)
	}
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || changed {
		t.Fatalf("not stable: %v %v", changed, err)
	}
	// Sorting switched on later: both are read.
	write(t, filepath.Join(devs, "odin", "saves", "Snes9x", "Chrono Trigger.srm"))
	if _, err := Import(ctx, store, devs, "odin"); err != nil {
		t.Fatal(err)
	}
	if ps, _ = profiles.Load(ctx, store.DB, "odin"); len(ps) != 2 {
		t.Fatalf("both layouts expected: %+v", ps)
	}
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || changed {
		t.Fatalf("not stable: %v %v", changed, err)
	}
	// The other way round, with nothing loose left.
	store, devs = libraryStore(t, []profiles.Profile{{Layout: "retroarch-flat", Cores: []profiles.Core{profiles.FlatCore(profiles.DefaultCores(), ".srm")}}}, "saves/mGBA/Metroid Fusion.srm")
	if _, err := Import(ctx, store, devs, "odin"); err != nil {
		t.Fatal(err)
	}
	if ps, _ = profiles.Load(ctx, store.DB, "odin"); len(ps) != 1 || ps[0].Layout != "retroarch" || ps[0].RootID != "retroarch-flat" {
		t.Fatalf("layout: %+v", ps)
	}
	if changed, err := Import(ctx, store, devs, "odin"); err != nil || changed {
		t.Fatalf("not stable: %v %v", changed, err)
	}
}
