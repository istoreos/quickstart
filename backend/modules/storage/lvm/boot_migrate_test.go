package lvm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVolumeBootMigrationOnlyReplacesExactOwnedScript(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "quickstart-volume-boot-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	path := filepath.Join(root, "quickstart-volumes")
	if err := migrateVolumeBootScript(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("migration created absent script", err)
	}
	if err := os.WriteFile(path, []byte(oldVolumeBootScript), 0755); err != nil {
		t.Fatal(err)
	}
	if err := migrateVolumeBootScript(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != volumeBootScript {
		t.Fatal("old script was not migrated", err)
	}
	if err := migrateVolumeBootScript(path); err != nil {
		t.Fatal("new script is not idempotent", err)
	}
	if err := os.WriteFile(path, []byte(standaloneVolumeBootScript), 0755); err != nil {
		t.Fatal(err)
	}
	if err := migrateVolumeBootScript(path); err != nil {
		t.Fatal("standalone boot script was not migrated", err)
	}
	raw, err = os.ReadFile(path)
	if err != nil || string(raw) != volumeBootScript {
		t.Fatal("standalone script retained obsolete executable", err)
	}
	if err := os.WriteFile(path, []byte("custom boot script"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := migrateVolumeBootScript(path); err == nil {
		t.Fatal("foreign script replaced")
	}
	raw, err = os.ReadFile(path)
	if err != nil || string(raw) != "custom boot script" {
		t.Fatal("foreign script changed", err)
	}
}

func TestVolumeKeepMigrationOnlyReplacesExactOwnedList(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "quickstart-volume-keep-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	path := filepath.Join(root, "quickstart-volumes")
	if err := migrateVolumeKeepEntries(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("migration created absent keep list", err)
	}
	if err := os.WriteFile(path, []byte(oldVolumeKeepEntries), 0644); err != nil {
		t.Fatal(err)
	}
	if err := migrateVolumeKeepEntries(path); err != nil {
		t.Fatal("old keep list was not migrated", err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != volumeKeepEntries {
		t.Fatal("old keep list was not replaced exactly", err)
	}
	if err := migrateVolumeKeepEntries(path); err != nil {
		t.Fatal("new keep list is not idempotent", err)
	}
	if err := os.WriteFile(path, []byte("custom keep list\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := migrateVolumeKeepEntries(path); err == nil {
		t.Fatal("foreign keep list replaced")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "custom keep list\n" {
		t.Fatal("foreign keep list changed", err)
	}
}
