package ext4

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestAtomicFstabPreservesOtherBindingsAndAnonymousOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fstab")
	uuid := "12121212-1212-4212-8212-121212121212"
	original := "config global\n option auto_mount '0'\nconfig mount\n option uuid '" + uuid + "'\n option target '/mnt/original'\n option enabled '1'\n option custom 'keep-me'\nconfig mount 'other'\n option uuid '34343434-3434-4434-8434-343434343434'\n option target '/mnt/other'\n option enabled '1'\n"
	if err := os.WriteFile(path, []byte(original), 0640); err != nil {
		t.Fatal(err)
	}
	pending := func(context.Context) error { return nil }
	if err := updateFstabFile(context.Background(), dir, uuid, "", false, pending); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mounts, err := inventory.ParseFstab(raw)
	if err != nil || len(mounts) != 2 || mounts[0].Enabled != "0" || mounts[1].Enabled != "1" || !strings.Contains(string(raw), "keep-me") || !strings.Contains(string(raw), "auto_mount") {
		t.Fatal(string(raw), err)
	}
	newUUID := "56565656-5656-4656-8656-565656565656"
	if err = updateFstabFile(context.Background(), dir, newUUID, "/mnt/original", true, pending); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mounts, err = inventory.ParseFstab(raw)
	if err != nil || len(mounts) != 3 || mounts[0].Enabled != "0" || mounts[2].UUID != newUUID || mounts[2].Enabled != "1" {
		t.Fatal(string(raw), err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0640 {
		t.Fatal("permissions changed", info.Mode())
	}
}

func TestAtomicFstabRefusesPendingOrConcurrentChanges(t *testing.T) {
	for _, change := range []string{"pending", "concurrent"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fstab")
			original := []byte("config global\n option auto_mount '0'\n")
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			calls := 0
			pending := func(context.Context) error {
				calls++
				if change == "pending" {
					return errors.New("pending edit")
				}
				if calls == 2 {
					return os.WriteFile(path, []byte("config global\n option external 'preserved'\n"), 0600)
				}
				return nil
			}
			err := updateFstabFile(context.Background(), dir, "12121212-1212-4212-8212-121212121212", "/mnt/new", true, pending)
			if err == nil {
				t.Fatal("concurrent edit overwritten")
			}
			raw, _ := os.ReadFile(path)
			if change == "pending" && !bytes.Equal(raw, original) {
				t.Fatal(string(raw))
			}
			if change == "concurrent" && (!bytes.Contains(raw, []byte("preserved")) || bytes.Contains(raw, []byte("/mnt/new"))) {
				t.Fatal(string(raw))
			}
		})
	}
}

func TestReleaseMountFileRemovesOnlyExactBinding(t *testing.T) {
	const uuid = "12121212-1212-4212-8212-121212121212"
	const other = "34343434-3434-4434-8434-343434343434"
	entry := "config mount 'owned'\n option uuid '" + uuid + "'\n option target '/mnt/owned'\n option enabled '1'\n option fstype 'ext4'\n"
	sibling := "config mount 'other'\n option uuid '" + other + "'\n option target '/mnt/other'\n option enabled '1'\n"
	for _, tc := range []struct {
		name, original, target string
		allowed                bool
	}{
		{"exact", entry + sibling, "/mnt/owned", true},
		{"anonymous", strings.Replace(entry, "config mount 'owned'", "config mount", 1) + sibling, "/mnt/owned", false},
		{"wrong target", entry + sibling, "/mnt/wrong", false},
		{"duplicate uuid", entry + entry + sibling, "/mnt/owned", false},
		{"other source", strings.Replace(entry, "option fstype", "option device '/dev/sda1'\n option fstype", 1) + sibling, "/mnt/owned", false},
		{"target collision", entry + strings.Replace(sibling, "/mnt/other", "/mnt/owned", 1), "/mnt/owned", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fstab")
			if err := os.WriteFile(path, []byte(tc.original), 0640); err != nil {
				t.Fatal(err)
			}
			err := removeMountFile(context.Background(), dir, uuid, tc.target, func(context.Context) error { return nil })
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.allowed {
				if err != nil || strings.Contains(string(raw), uuid) || !strings.Contains(string(raw), other) {
					t.Fatal(err, string(raw))
				}
			} else if err == nil || string(raw) != tc.original {
				t.Fatal(err, string(raw))
			}
		})
	}
}

func TestReleaseMountFilePreservesConcurrentConfiguration(t *testing.T) {
	const uuid = "12121212-1212-4212-8212-121212121212"
	dir := t.TempDir()
	path := filepath.Join(dir, "fstab")
	original := []byte("config mount 'owned'\n option uuid '" + uuid + "'\n option target '/mnt/owned'\n option enabled '1'\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	err := removeMountFile(context.Background(), dir, uuid, "/mnt/owned", func(context.Context) error {
		calls++
		if calls == 2 {
			return os.WriteFile(path, append(original, []byte("config global\n option auto_mount '0'\n")...), 0600)
		}
		return nil
	})
	raw, readErr := os.ReadFile(path)
	if readErr != nil || err == nil || !strings.Contains(string(raw), "auto_mount") || !strings.Contains(string(raw), uuid) {
		t.Fatal(err, readErr, string(raw))
	}
}
