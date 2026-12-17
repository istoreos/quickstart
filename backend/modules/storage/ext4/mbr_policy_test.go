package ext4

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/digineo/go-uci"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestMBRDisabledOldUUIDPolicyPreservesActualTypeAndExistingChoices(t *testing.T) {
	for _, fs := range []struct{ kind, uuid string }{{"ext4", "01234567-89ab-cdef-0123-456789abcdef"}, {"vfat", "1234-ABCD"}, {"ntfs", "0123456789ABCDEF"}, {"exfat", "4321-DCBA"}} {
		for _, existing := range []bool{false, true} {
			t.Run(fs.kind+map[bool]string{false: "-missing", true: "-existing"}[existing], func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "fstab")
				original := "config global\n option anon_mount '1'\nconfig mount 'other'\n option uuid '11111111-1111-4111-8111-111111111111'\n option target '/mnt/other'\n option enabled '1'\n option custom 'keep'\n"
				if existing {
					original += "config mount 'old'\n option uuid '" + fs.uuid + "'\n option fstype '" + fs.kind + "'\n option target '/mnt/manual'\n option options 'ro,noatime'\n option custom 'retained'\n option enabled '1'\n"
				}
				if err := os.WriteFile(path, []byte(original), 0640); err != nil {
					t.Fatal(err)
				}
				created, err := ensureDisabledDataMountFile(context.Background(), dir, fs.uuid, "/mnt/fallback", fs.kind, func(context.Context) error { return nil })
				if err != nil || created == existing {
					t.Fatal(created, err)
				}
				raw, _ := os.ReadFile(path)
				mounts, err := inventory.ParseFstab(raw)
				if err != nil || len(mounts) != 2 || mounts[0].Enabled != "1" || mounts[1].UUID != fs.uuid || mounts[1].Enabled != "0" {
					t.Fatal(string(raw), err)
				}
				expected := "/mnt/fallback"
				if existing {
					expected = "/mnt/manual"
				}
				if mounts[1].Target != expected || existing && mounts[1].Options != "ro,noatime" {
					t.Fatal("old directory or options overwritten", mounts)
				}
				tree := uci.NewTree(dir)
				if err := tree.LoadConfig("fstab", true); err != nil {
					t.Fatal(err)
				}
				kind, ok := tree.Get("fstab", mounts[1].Section, "fstype")
				if !ok || len(kind) != 1 || kind[0] != fs.kind {
					t.Fatal("disabled data was mislabeled as EXT4", kind)
				}
				info, _ := os.Stat(path)
				if info.Mode().Perm() != 0640 {
					t.Fatal("configuration mode changed")
				}
			})
		}
	}
}

func TestMBRUUIDPolicyCannotEnableForeignFilesystemOrIgnorePendingState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fstab")
	original := []byte("config global\n option anon_mount '1'\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureDisabledDataMountFile(context.Background(), dir, "1234-ABCD", "/mnt/data", "vfat", func(context.Context) error { return errors.New("pending") }); err == nil {
		t.Fatal("pending edits ignored")
	}
	if _, err := writeFstabFileType(context.Background(), dir, "1234-ABCD", "/mnt/data", true, fstabPolicy, "vfat", func(context.Context) error { return nil }); err == nil {
		t.Fatal("MBR policy enabled a foreign filesystem")
	}
	if _, err := ensureDisabledDataMountFile(context.Background(), dir, "invalid", "/mnt/data", "vfat", func(context.Context) error { return nil }); err == nil {
		t.Fatal("unverified UUID persisted")
	}
	raw, _ := os.ReadFile(path)
	if !bytes.Equal(raw, original) {
		t.Fatal("rejected policy changed configuration")
	}
}
