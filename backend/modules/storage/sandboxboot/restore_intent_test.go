package sandboxboot

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restoreFixture(t *testing.T) (RestoreIntent, Firmware) {
	t.Helper()
	_, root, _ := proofFixture()
	_, fw := firmwareFixture(t)
	fw.Version = 2
	root.Phase = "active"
	root.ObservedBootID = "44444444-4444-4444-8444-444444444444"
	root.FirmwareID = fw.ID()
	intent := RestoreIntent{Version: 1, TaskID: strings.Repeat("c", 64), Root: root, PointID: strings.Repeat("d", 32), SnapshotUUID: "snapshot-one", Base: BaseIdentity{Version: 1, FirmwareID: root.FirmwareID, BaseUUID: root.BaseUUID, Digest: strings.Repeat("e", 64), Objects: 1, Bytes: 10}, BeforeBootID: root.ObservedBootID, Phase: "requested", UpdatedAt: "2026-12-01T00:00:00Z"}
	if err := intent.Validate(); err != nil {
		t.Fatal(err)
	}
	return intent, fw
}
func writingRestore(r RestoreIntent) RestoreIntent {
	r.Phase = "writing"
	r.WriteBootID = "55555555-5555-4555-8555-555555555555"
	r.SourceSHA256 = strings.Repeat("f", 64)
	r.ChangedBytes = 65536
	return r
}
func copiedRestore(r RestoreIntent) RestoreIntent {
	r = writingRestore(r)
	r.Phase = "copied"
	r.WrittenBytes = r.ChangedBytes
	r.VerifiedBytes = 134217728
	return r
}
func TestRestoreStoreRequiresIntentThenDurableWriteThenReadback(t *testing.T) {
	r, _ := restoreFixture(t)
	store := RestoreStore{Path: filepath.Join(restoreStateTestDir(t), "restore.json")}
	raw, err := store.Save(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"writing", "copied", "boot-verified", "cleanup-pending", "done"} {
		switch phase {
		case "writing":
			r = writingRestore(r)
		case "copied":
			r = copiedRestore(r)
		case "boot-verified":
			r.Phase = phase
			r.ObservedBootID = r.WriteBootID
		default:
			r.Phase = phase
		}
		raw, err = store.Save(r, raw)
		if err != nil {
			t.Fatal(phase, err)
		}
	}
	loaded, actual, err := store.Load()
	if err != nil || loaded.Phase != "done" || !bytes.Equal(actual, raw) {
		t.Fatal(loaded, err)
	}
	next, _ := restoreFixture(t)
	next.TaskID = strings.Repeat("1", 64)
	if _, err = store.Save(next, raw); err != nil {
		t.Fatal("explicit new task after done", err)
	}
}
func TestRestoreIntentNeverRebindsOrReplaysInterruptedWork(t *testing.T) {
	for _, change := range []string{"task", "root", "point", "snapshot", "base", "before-boot", "source-digest", "write-boot", "rewind", "skip-copy", "interrupted-replay", "cleanup-replay", "stale-cas"} {
		t.Run(change, func(t *testing.T) {
			r, _ := restoreFixture(t)
			store := RestoreStore{Path: filepath.Join(restoreStateTestDir(t), "restore.json")}
			raw, err := store.Save(r, nil)
			if err != nil {
				t.Fatal(err)
			}
			r = writingRestore(r)
			raw, err = store.Save(r, raw)
			if err != nil {
				t.Fatal(err)
			}
			next := r
			switch change {
			case "task":
				next.TaskID = strings.Repeat("2", 64)
			case "root":
				next.Root.TaskID = strings.Repeat("2", 64)
			case "point":
				next.PointID = strings.Repeat("2", 32)
			case "snapshot":
				next.SnapshotUUID = "another"
			case "base":
				next.Base.Digest = strings.Repeat("2", 64)
			case "before-boot":
				next.BeforeBootID = next.Root.BeforeBootID
			case "source-digest":
				next.SourceSHA256 = strings.Repeat("2", 64)
			case "write-boot":
				next.WriteBootID = "66666666-6666-4666-8666-666666666666"
			case "rewind":
				next.Phase = "requested"
				next.WriteBootID = ""
			case "skip-copy":
				next.Phase = "boot-verified"
			case "interrupted-replay":
				next.Phase = "interrupted"
				raw, err = store.Save(next, raw)
				if err != nil {
					t.Fatal(err)
				}
				next.Phase = "writing"
			case "cleanup-replay":
				next = copiedRestore(r)
				raw, err = store.Save(next, raw)
				if err != nil {
					t.Fatal(err)
				}
				next.Phase = "boot-verified"
				next.ObservedBootID = next.WriteBootID
				raw, err = store.Save(next, raw)
				if err != nil {
					t.Fatal(err)
				}
				next.Phase = "cleanup-pending"
				raw, err = store.Save(next, raw)
				if err != nil {
					t.Fatal(err)
				}
				next.Phase = "writing"
				next.ObservedBootID = ""
			case "stale-cas":
				raw = nil
			}
			if _, err = store.Save(next, raw); err == nil {
				t.Fatal("changed/replayed intent accepted")
			}
		})
	}
}
func TestRestoreBootGateBlocksPartialUnknownAndUnverifiedBoot(t *testing.T) {
	requested, fw := restoreFixture(t)
	boot := "55555555-5555-4555-8555-555555555555"
	for _, state := range []string{"none", "requested", "writing", "interrupted", "rejected", "copied", "copied-other-boot", "boot-verified", "cleanup-pending", "done", "legacy-firmware", "other-root"} {
		t.Run(state, func(t *testing.T) {
			r := requested
			root := r.Root
			f := fw
			switch state {
			case "writing", "interrupted":
				r = writingRestore(r)
				r.Phase = state
			case "rejected":
				r.Phase = state
			case "copied", "copied-other-boot":
				r = copiedRestore(r)
				if state == "copied-other-boot" {
					r.WriteBootID = "66666666-6666-4666-8666-666666666666"
				}
			case "boot-verified", "cleanup-pending", "done":
				r = copiedRestore(r)
				r.Phase = state
				r.ObservedBootID = boot
				root.ObservedBootID = boot
			case "legacy-firmware":
				f.Version = 1
			case "other-root":
				root.Volume.UUID = "other"
			}
			intent := &r
			if state == "none" {
				intent = nil
			}
			err := restoreBootDecision(intent, root, f, boot)
			allowed := state == "none" || state == "copied" || state == "boot-verified" || state == "cleanup-pending" || state == "done"
			if (err == nil) != allowed {
				t.Fatalf("state=%s allowed=%v error=%v", state, allowed, err)
			}
		})
	}
}
func TestRestoreStoreRejectsMissingOrderAndUntrustedState(t *testing.T) {
	r, _ := restoreFixture(t)
	for _, kind := range []string{"initial-copied", "writable", "symlink", "unknown-field", "trailing-json"} {
		t.Run(kind, func(t *testing.T) {
			store := RestoreStore{Path: filepath.Join(restoreStateTestDir(t), "restore.json")}
			if kind == "initial-copied" {
				if _, err := store.Save(copiedRestore(r), nil); err == nil {
					t.Fatal("missing requested intent accepted")
				}
				return
			}
			raw, err := store.Save(r, nil)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "writable":
				os.Chmod(store.Path, 0666)
			case "symlink":
				os.Remove(store.Path)
				os.Symlink("/dev/null", store.Path)
			case "unknown-field":
				raw = append(raw[:len(raw)-1], []byte(`,"accept":true}`)...)
				os.WriteFile(store.Path, raw, 0600)
			case "trailing-json":
				os.WriteFile(store.Path, append(raw, []byte(`{}`)...), 0600)
			}
			if _, _, err := store.Load(); err == nil {
				t.Fatal("untrusted state accepted")
			}
		})
	}
}
func TestRestoreFirmwareVersionIsExplicitAndPreservesLegacy(t *testing.T) {
	_, f := firmwareFixture(t)
	if f.Validate() != nil || f.RootRestoreCapable() {
		t.Fatal("legacy capability changed")
	}
	old := f.ID()
	f.Version = 2
	if f.Validate() != nil || !f.RootRestoreCapable() || f.ID() == old {
		t.Fatal("restore firmware identity not versioned")
	}
	f.Version = 6
	if f.Validate() == nil || f.RootRestoreCapable() {
		t.Fatal("unknown version admitted")
	}
}

// The shared build-cache project directory is intentionally group-writable.
// Exercise statefile's unchanged descriptor-walk policy in a tiny owned /tmp
// fixture rather than chmod a shared cache or weaken production trust checks.
func restoreStateTestDir(t *testing.T) string {
	t.Helper()
	p, err := os.MkdirTemp("/tmp", "quickstart-root-restore-state-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(p) })
	return p
}

func TestRestoreFailureUsesCommittedPhaseAfterUnknownPersistResult(t *testing.T) {
	for _, phase := range []string{"requested", "writing", "copied"} {
		t.Run(phase, func(t *testing.T) {
			request, _ := restoreFixture(t)
			store := RestoreStore{Path: filepath.Join(restoreStateTestDir(t), "restore.json")}
			raw, e := store.Save(request, nil)
			if e != nil {
				t.Fatal(e)
			}
			r := request
			if phase != "requested" {
				r = writingRestore(r)
				raw, e = store.Save(r, raw)
				if e != nil {
					t.Fatal(e)
				}
			}
			if phase == "copied" {
				r = copiedRestore(r)
				raw, e = store.Save(r, raw)
				if e != nil {
					t.Fatal(e)
				}
			}
			// The caller may think a later save failed before or after rename. Only the
			// canonical record determines whether target bytes could have been written.
			if e = store.RecordFailure(request); e != nil {
				t.Fatal(e)
			}
			actual, _, e := store.Load()
			if e != nil {
				t.Fatal(e)
			}
			expected := "interrupted"
			if phase == "requested" {
				expected = "rejected"
			}
			if actual.Phase != expected {
				t.Fatal("unsafe failure observation", actual)
			}
			if e = store.RecordFailure(request); e != nil {
				t.Fatal("failure observation not idempotent", e)
			}
		})
	}
}
