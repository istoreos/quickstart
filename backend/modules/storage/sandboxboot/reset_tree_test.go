package sandboxboot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func resetTreeFixture(t *testing.T) (string, *os.File, *os.File) {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"upper", "work"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) *os.File {
		f, err := os.Open(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	return root, open("upper"), open("work")
}

func TestResetTreeClearsOnlyUpperWorkWithoutFollowingLinksAndPreservesTopDirectories(t *testing.T) {
	root, upper, work := resetTreeFixture(t)
	outside := t.TempDir()
	keep := filepath.Join(outside, "independent")
	if err := os.WriteFile(keep, []byte("independent content"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "marker"), []byte("fixed-volume-marker"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "upper/etc/config"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "upper/etc/config/system"), []byte("old root changes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "upper/escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(keep, filepath.Join(root, "upper/hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "work/kernel-work"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "work/kernel-work/old"), []byte("old work"), 0600); err != nil {
		t.Fatal(err)
	}
	var before [2]unix.Stat_t
	for i, f := range []*os.File{upper, work} {
		if err := unix.Fstat(int(f.Fd()), &before[i]); err != nil {
			t.Fatal(err)
		}
	}
	writing, prepared, synced := false, false, false
	hooks := rootResetHooks{Admit: func(context.Context) error { return nil }, Sync: func() error { synced = true; return nil }, Phase: func(phase string, p rootResetProgress) error {
		if phase == "writing" {
			if _, err := os.Stat(filepath.Join(root, "upper/etc/config/system")); err != nil {
				t.Fatal("effect preceded durable phase", err)
			}
			writing = true
		} else if phase == "prepared" {
			if !writing || !synced {
				t.Fatal("prepared before persistence/sync")
			}
			prepared = true
		}
		return nil
	}}
	progress, err := clearRootUpperWork(context.Background(), upper, work, hooks)
	if err != nil || !prepared || progress.Objects != progress.RemovedObjects || progress.Objects < 6 || len(progress.ManifestSHA256) != 64 {
		t.Fatal(progress, err)
	}
	for i, f := range []*os.File{upper, work} {
		var after unix.Stat_t
		if err = unix.Fstat(int(f.Fd()), &after); err != nil {
			t.Fatal(err)
		}
		if before[i].Dev != after.Dev || before[i].Ino != after.Ino || before[i].Mode != after.Mode || before[i].Uid != after.Uid || before[i].Gid != after.Gid {
			t.Fatal("top directory replaced or metadata changed")
		}
		names, err := os.ReadDir(f.Name())
		if err != nil || len(names) != 0 {
			t.Fatal(names, err)
		}
	}
	if raw, err := os.ReadFile(keep); err != nil || string(raw) != "independent content" {
		t.Fatal("followed escape/hardlink", err)
	}
	if raw, err := os.ReadFile(filepath.Join(root, "marker")); err != nil || string(raw) != "fixed-volume-marker" {
		t.Fatal("removed marker", err)
	}
}

func TestResetTreeRequiresOwnerAdmissionAndWritingPersistenceBeforeAnyUnlink(t *testing.T) {
	for _, mode := range []string{"owner", "phase", "cancel", "same-directory", "different-mount"} {
		t.Run(mode, func(t *testing.T) {
			root, upper, work := resetTreeFixture(t)
			path := filepath.Join(root, "upper/keep")
			if err := os.WriteFile(path, []byte("preserve until confirmation"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hooks := rootResetHooks{Admit: func(context.Context) error {
				if mode == "owner" {
					return errors.New("owner facts unknown")
				}
				return nil
			}, Phase: func(state string, p rootResetProgress) error {
				if mode == "phase" {
					return errors.New("writing persistence failed")
				}
				if mode == "cancel" {
					cancel()
				}
				if state == "prepared" {
					t.Fatal("premature prepared")
				}
				return nil
			}, Sync: func() error { t.Fatal("no unlink should need sync"); return nil }}
			if mode == "same-directory" {
				work = upper
			}
			if mode == "different-mount" {
				other, err := os.Open("/dev/shm")
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				work = other
			}
			progress, err := clearRootUpperWork(ctx, upper, work, hooks)
			if err == nil || progress.RemovedObjects != 0 {
				t.Fatal(mode, progress, err)
			}
			if raw, err := os.ReadFile(path); err != nil || string(raw) != "preserve until confirmation" {
				t.Fatal("unconfirmed mutation", mode, err)
			}
		})
	}
}

func TestResetTreePartialEffectOrSyncFailureNeverClaimsPrepared(t *testing.T) {
	for _, mode := range []string{"partial-admission", "sync", "swapped-entry"} {
		t.Run(mode, func(t *testing.T) {
			root, upper, work := resetTreeFixture(t)
			for i := 0; i < 300; i++ {
				if err := os.WriteFile(filepath.Join(root, "upper", fmt.Sprintf("file-%03d", i)), []byte("old"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			writing, syncs := false, 0
			hooks := rootResetHooks{Admit: func(context.Context) error {
				if mode == "partial-admission" && writing {
					entries, _ := os.ReadDir(filepath.Join(root, "upper"))
					if len(entries) < 300 {
						return errors.New("current owner/headroom changed")
					}
				}
				return nil
			}, Phase: func(state string, _ rootResetProgress) error {
				if state == "prepared" {
					t.Fatal("unknown/partial result claimed prepared")
				}
				writing = true
				if mode == "swapped-entry" {
					if err := os.Rename(filepath.Join(root, "upper/file-000"), filepath.Join(root, "outside-original")); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink("/not-a-reset-target", filepath.Join(root, "upper/file-000")); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			}, Sync: func() error {
				syncs++
				if mode == "sync" {
					return errors.New("durability unknown")
				}
				return nil
			}}
			progress, err := clearRootUpperWork(context.Background(), upper, work, hooks)
			if err == nil || !writing {
				t.Fatal(mode, progress, err)
			}
			if mode == "partial-admission" && (progress.RemovedObjects != 256 || syncs != 1) {
				t.Fatal("partial effect not retained/synced", progress, syncs)
			}
			if mode == "sync" && (progress.RemovedObjects != 300 || syncs < 1) {
				t.Fatal(progress, syncs)
			}
			if mode == "swapped-entry" && !strings.Contains(err.Error(), "ROOT_RESET_ENTRY_CHANGED") {
				t.Fatal("swapped symlink followed", err)
			}
		})
	}
}

func TestResetTreeDepthLimitRejectsBeforeWriting(t *testing.T) {
	root, upper, work := resetTreeFixture(t)
	path := filepath.Join(root, "upper")
	for i := 0; i < 65; i++ {
		path = filepath.Join(path, "d")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	called := false
	progress, err := clearRootUpperWork(context.Background(), upper, work, rootResetHooks{Admit: func(context.Context) error { return nil }, Phase: func(string, rootResetProgress) error { called = true; return nil }, Sync: func() error { called = true; return nil }})
	if err == nil || called || progress.RemovedObjects != 0 {
		t.Fatal("unbounded scan wrote root", progress, err)
	}
}
