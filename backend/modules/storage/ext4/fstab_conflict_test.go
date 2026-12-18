package ext4

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"os"
	"path/filepath"
	"testing"
)

func TestFstabRevalidatesDestinationOnItsOwnTransactionSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fstab")
	original := []byte("config global\n option auto_mount '0'\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	pending := func(context.Context) error {
		calls++
		if calls == 1 {
			return os.WriteFile(path, []byte("config global\n option auto_mount '0'\nconfig mount 'concurrent'\n option uuid '34343434-3434-4434-8434-343434343434'\n option target '/mnt/review-data'\n option enabled '1'\n"), 0600)
		}
		return nil
	}
	err := updateFstabFile(context.Background(), dir, "12121212-1212-4212-8212-121212121212", "/mnt/review-data", true, pending)
	raw, _ := os.ReadFile(path)
	mounts, parseErr := inventory.ParseFstab(raw)
	if parseErr != nil {
		t.Fatal(parseErr)
	}
	active := 0
	for _, mount := range mounts {
		if mount.Target == "/mnt/review-data" && mount.Enabled == "1" {
			active++
		}
	}
	if active != 1 {
		t.Fatalf("concurrent binding was changed: %s", raw)
	}
	if err == nil {
		t.Fatalf("accepted changed destination and committed %d active bindings: %s", active, raw)
	}
}
