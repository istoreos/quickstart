package hotplug

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestEditorHotplugLeaseIsScopedAndDoesNotLeavePersistentSuppression(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	f, err := beginEditor(path, []string{"sda", "sda3"})
	if err != nil {
		t.Fatal(err)
	}
	if skip, err := editorSuppressed(path, "sda3"); !skip || err != nil {
		t.Fatal(skip, err)
	}
	if skip, err := editorSuppressed(path, "sdb1"); skip || err != nil {
		t.Fatal(skip, err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if skip, err := editorSuppressed(path, "sda3"); skip || err != nil {
		t.Fatal("stale suppression", skip, err)
	}
}

func TestEditorHotplug128PartitionSetWithinExistingLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	names := []string{"nvme0n1"}
	for i := 1; i <= 128; i++ {
		names = append(names, fmt.Sprint("nvme0n1p", i))
	}
	f, err := beginEditor(path, names)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, n := range names {
		if skip, err := editorSuppressed(path, n); !skip || err != nil {
			t.Fatal(n, skip, err)
		}
	}
	if skip, err := editorSuppressed(path, "nvme1n1p128"); skip || err != nil {
		t.Fatal("unrelated disk suppressed", skip, err)
	}
}
