package ext4

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestMountPolicyDisabledKeepsSelectedPathForNewAndExistingUUID(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "relocated"}[existing], func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fstab")
			uuid := "12121212-1212-4212-8212-121212121212"
			original := "config global\n option auto_mount '0'\nconfig mount 'other'\n option uuid '34343434-3434-4434-8434-343434343434'\n option target '/mnt/other'\n option enabled '1'\n"
			if existing {
				original += "config mount 'data'\n option uuid '" + uuid + "'\n option target '/mnt/original'\n option enabled '1'\n option custom 'keep-me'\n"
			}
			if e := os.WriteFile(path, []byte(original), 0640); e != nil {
				t.Fatal(e)
			}
			if e := configureMountFile(context.Background(), dir, uuid, "/mnt/manual", false, func(context.Context) error { return nil }); e != nil {
				t.Fatal(e)
			}
			raw, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			mounts, e := inventory.ParseFstab(raw)
			if e != nil {
				t.Fatal(e)
			}
			matches := 0
			for _, m := range mounts {
				if m.UUID == uuid {
					matches++
					if m.Target != "/mnt/manual" || m.Enabled != "0" {
						t.Fatalf("actual policy: %+v", m)
					}
				}
				if m.Section == "other" && (m.Target != "/mnt/other" || m.Enabled != "1") {
					t.Fatal("unrelated binding changed")
				}
			}
			if matches != 1 {
				t.Fatalf("expected one disabled UUID policy, got %d", matches)
			}
		})
	}
}

func TestEditorEnsureDisabledCreatesMissingButPreservesExistingManualPolicy(t *testing.T) {
	uuid := "12121212-1212-4212-8212-121212121212"
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "manual"}[existing], func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fstab")
			original := "config global\n option port_mount '1'\n option anon_mount '0'\nconfig mount 'other'\n option uuid '34343434-3434-4434-8434-343434343434'\n option target '/mnt/fallback'\n option enabled '1'\n"
			fallback := "/mnt/new-disabled"
			if existing {
				original += "config mount 'manual'\n option uuid '" + uuid + "'\n option target '/mnt/manual'\n option enabled '1'\n option options 'noatime'\n option custom 'keep-me'\n"
				fallback = "/mnt/fallback"
			}
			if err := os.WriteFile(path, []byte(original), 0640); err != nil {
				t.Fatal(err)
			}
			created, err := ensureDisabledMountFile(context.Background(), dir, uuid, fallback, func(context.Context) error { return nil })
			if err != nil || created == existing {
				t.Fatal(created, err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			mounts, err := inventory.ParseFstab(raw)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, m := range mounts {
				if m.UUID == uuid {
					count++
					expected := fallback
					if existing {
						expected = "/mnt/manual"
					}
					if m.Target != expected || m.Enabled != "0" || existing && m.Options != "noatime" {
						t.Fatal(m)
					}
				}
				if m.Section == "other" && (m.Target != "/mnt/fallback" || m.Enabled != "1") {
					t.Fatal("unrelated policy changed", m)
				}
			}
			if count != 1 || !strings.Contains(string(raw), "port_mount '1'") || existing && !strings.Contains(string(raw), "keep-me") {
				t.Fatal("policy fields lost", string(raw))
			}
			info, _ := os.Stat(path)
			if info.Mode().Perm() != 0640 {
				t.Fatal(info.Mode())
			}
			created, err = ensureDisabledMountFile(context.Background(), dir, uuid, "/mnt/another-fallback", func(context.Context) error { return nil })
			if err != nil || created {
				t.Fatal(created, err)
			}
			again, _ := os.ReadFile(path)
			if string(again) != string(raw) {
				t.Fatal("retry rewrote target or fields")
			}
		})
	}
}
func TestEditorEnsureDisabledStopsOnUnknownPendingConflictAndChangedConfig(t *testing.T) {
	uuid := "12121212-1212-4212-8212-121212121212"
	for _, mode := range []string{"syntax", "pending", "target", "changed"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fstab")
			original := "config global\n option port_mount '1'\n"
			if mode == "syntax" {
				original = "config mount 'broken\n"
			}
			if mode == "target" {
				original += "config mount 'other'\n option uuid '34343434-3434-4434-8434-343434343434'\n option target '/mnt/fallback'\n option enabled '1'\n"
			}
			if err := os.WriteFile(path, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			calls := 0
			pending := func(context.Context) error {
				calls++
				if mode == "pending" {
					return errors.New("pending")
				}
				if mode == "changed" && calls == 2 {
					return os.WriteFile(path, []byte(original+"# external edit\n"), 0644)
				}
				return nil
			}
			created, err := ensureDisabledMountFile(context.Background(), dir, uuid, "/mnt/fallback", pending)
			if err == nil || created {
				t.Fatal("unsafe ensure accepted", created, err)
			}
			expected := original
			if mode == "changed" {
				expected += "# external edit\n"
			}
			raw, _ := os.ReadFile(path)
			if string(raw) != expected {
				t.Fatal("foreign bytes overwritten")
			}
		})
	}
}
