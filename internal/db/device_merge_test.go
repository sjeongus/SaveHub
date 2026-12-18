package db

import (
	"context"
	"path/filepath"
	"testing"
)

// Re-registering a device without a root or folders (e.g. `savehub add-device
// --id x --name y`) must keep where its folders live.
func TestMergeExistingDeviceKeepsRootAndFolders(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	orig := Device{ID: "thor", DisplayName: "AYN Thor", RootPath: "savehub/thor",
		Folders: []DeviceFolder{{FolderID: "f-saves", SubPath: "saves"}, {FolderID: "f-states", SubPath: "states"}}}
	if err := UpsertDevice(ctx, s.DB, orig); err != nil {
		t.Fatal(err)
	}
	m := MergeExistingDevice(ctx, s.DB, Device{ID: "thor", DisplayName: "Thor"})
	if m.RootPath != "savehub/thor" || len(m.Folders) != 2 || m.DisplayName != "Thor" {
		t.Fatalf("merge lost fields: %+v", m)
	}
	if err := UpsertDevice(ctx, s.DB, m); err != nil {
		t.Fatal(err)
	}
	got, _ := GetDevice(ctx, s.DB, "thor")
	if got.RootPath != "savehub/thor" || len(got.Folders) != 2 {
		t.Fatalf("stored device changed: %+v", got)
	}
}

func TestIgnoredPeers(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := SetPeerIgnored(ctx, s.DB, "AAA", "Chiwa", true); err != nil {
		t.Fatal(err)
	}
	_ = SetPeerIgnored(ctx, s.DB, "AAA", "", true) // re-ignore keeps the name
	ps, _ := ListIgnoredPeers(ctx, s.DB)
	if len(ps) != 1 || ps[0].Name != "Chiwa" {
		t.Fatalf("got %+v", ps)
	}
	_ = SetPeerIgnored(ctx, s.DB, "AAA", "", false)
	if ps, _ = ListIgnoredPeers(ctx, s.DB); len(ps) != 0 {
		t.Fatalf("unignore failed: %+v", ps)
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}
