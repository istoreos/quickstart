package ownership

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRegistryPublishesAndRetiresStableVGOwnership(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-vg-owner-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	list := filepath.Join(dir, "owned-vgs.list")
	store := Store{Path: filepath.Join(dir, "registry.json"), VGListPath: list}
	registry := validRegistry()
	registry.Pools[0].VGUUID = "vm20Pl-Ud5r-fpeR-ypaZ-ct4n-64Nw-8ov0PT"
	if err := store.Save(registry, nil); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(list)
	if err != nil || string(content) != "vm20PlUd5rfpeRypaZct4n64Nw8ov0PT\n" {
		t.Fatal("owned VG was not published", string(content), err)
	}
	_, raw, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	registry.Pools = []Pool{}
	registry.Volumes = []Volume{}
	if err = store.Save(registry, raw); err != nil {
		t.Fatal(err)
	}
	content, err = os.ReadFile(list)
	if err != nil || len(content) != 0 {
		t.Fatal("removed VG remained owned", string(content), err)
	}
}

func TestInvalidLegacyVGCanBeRemovedWithoutPublishingIt(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-vg-legacy-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "registry.json")
	legacy := Store{Path: path}
	if err := legacy.Save(validRegistry(), nil); err != nil {
		t.Fatal(err)
	}
	_, raw, err := legacy.Load()
	if err != nil {
		t.Fatal(err)
	}
	projected := Store{Path: path, VGListPath: filepath.Join(dir, "owned-vgs.list")}
	if err = projected.Save(Registry{Version: 1, Pools: []Pool{}, Volumes: []Volume{}}, raw); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(projected.VGListPath)
	if err != nil || len(content) != 0 {
		t.Fatal("invalid legacy VG remained listed", string(content), err)
	}
}
