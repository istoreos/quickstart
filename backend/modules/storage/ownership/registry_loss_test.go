package ownership

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingRegistryCannotReplaceProtectedVGList(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-lost-registry-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	list := filepath.Join(dir, "owned-vgs.list")
	oldVG := strings.Repeat("a", 32)
	if err := os.WriteFile(list, []byte(oldVG+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := Store{Path: filepath.Join(dir, "system-volumes.json"), VGListPath: list}
	newRegistry := validRegistry()
	newRegistry.Pools[0].VGUUID = strings.Repeat("b", 32)
	if err := store.Save(newRegistry, nil); err == nil {
		t.Fatal("missing registration replaced an existing protected VG list")
	}
	actual, err := os.ReadFile(list)
	if err != nil || string(actual) != oldVG+"\n" {
		t.Fatalf("old VG protection changed: %q, %v", actual, err)
	}
	if _, err := os.Stat(store.Path); !os.IsNotExist(err) {
		t.Fatalf("new registry persisted despite lost predecessor: %v", err)
	}
}
