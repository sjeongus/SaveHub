package simulate

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"savehub/internal/config"
	"savehub/internal/fakesetup"
	"savehub/internal/vault"
)

func cfgFor(dir string) config.Config {
	return config.Config{DBPath: filepath.Join(dir, "config", "savehub.db"), DataDir: filepath.Join(dir, "data"),
		DevicesDir: filepath.Join(dir, "devices")}
}

func treeHash(t *testing.T, root string) map[string]string {
	out := map[string]string{}
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			sha, _, _ := vault.HashFile(p)
			out[p] = sha
		}
		return nil
	})
	return out
}

func run(t *testing.T, scenario string) *Report {
	t.Helper()
	dir := filepath.Join(t.TempDir(), scenario)
	ctx := context.Background()
	if err := fakesetup.Build(ctx, dir, scenario); err != nil {
		t.Fatal(err)
	}
	before := treeHash(t, filepath.Join(dir, "devices"))
	rep, err := Run(ctx, cfgFor(dir), Options{TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	after := treeHash(t, filepath.Join(dir, "devices"))
	if len(before) != len(after) {
		t.Fatal("simulation touched the real device folders")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("simulation modified real file %s", k)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "data")); err == nil {
		t.Fatal("simulation wrote to the real DATA_DIR")
	}
	if len(rep.LostFiles) > 0 {
		t.Fatalf("data loss: %v", rep.LostFiles)
	}
	if !rep.Settled {
		t.Fatal("simulation did not settle")
	}
	return rep
}

func TestMigrationScenario(t *testing.T) {
	rep := run(t, fakesetup.Migration)
	var got []string
	for _, c := range rep.Conflicts {
		got = append(got, c.Game+"|"+c.Device+"|"+c.Reason)
	}
	sort.Strings(got)
	want := []string{
		"gba/metroid_fusion|rg35xxh_muos|failed_validation",
		"gba/pokemon_unbound|miyoo_mini_plus|diverged_offline",
		"gba/pokemon_unbound|miyoo_mini_plus|syncthing_conflict_file",
		"gba/pokemon_unbound|rg35xxh_muos|diverged_offline",
		"ps1/final_fantasy_vii|steam_deck|diverged_offline",
	}
	if len(got) != len(want) {
		t.Fatalf("conflicts:\n got %v\nwant %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("conflicts:\n got %v\nwant %v", got, want)
		}
	}
	for _, c := range rep.Changes {
		if c.Change == "deleted" {
			t.Fatalf("migration must never delete device files: %+v", c)
		}
		if c.Change == "modified" && c.Before != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
			t.Fatalf("migration overwrote a non-empty device file: %+v", c)
		}
	}
	// Newest copies win adoption.
	active := map[string]string{}
	for _, a := range rep.Active {
		active[a.Key] = a.Source
	}
	if active["gba/pokemon_unbound/battery//-1"] != "steam_deck" || active["ps1/final_fantasy_vii/battery//-1"] != "rg35xxh_muos" {
		t.Fatalf("newest copy did not win: %v", active)
	}
}

func TestObserveFirstScenarioWritesNothing(t *testing.T) {
	rep := run(t, fakesetup.ObserveFirst)
	if len(rep.Changes) != 0 {
		t.Fatalf("unsubscribed devices must not be written: %+v", rep.Changes)
	}
}

func TestSharedFolderScenarioIsRefused(t *testing.T) {
	rep := run(t, fakesetup.SharedFolder)
	if len(rep.Disabled) != 2 {
		t.Fatalf("both overlapping devices should be disabled: %v", rep.Disabled)
	}
	if len(rep.Changes) != 0 {
		t.Fatalf("unexpected device writes: %+v", rep.Changes)
	}
}
