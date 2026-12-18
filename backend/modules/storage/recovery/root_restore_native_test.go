package recovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func TestNativeRootRestoreReadOnlyDiagnosis(t *testing.T) {
	if os.Getenv("QS_NATIVE_ROOT_CLEANUP") != "restored-v2-20261201-r1" {
		t.Skip("fixed disposable restored VM opt-in required")
	}
	dmi, e := os.ReadFile("/sys/class/dmi/id/product_serial")
	if e != nil || strings.TrimSpace(string(dmi)) != "QS-M4-RESTORE-V2-20261201" {
		t.Fatal("VM fence")
	}
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if e = m.WithHostLease(ctx, func(ctx context.Context) error {
		status := (sandboxapp.Service{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}}).Status(ctx)
		s := reader.Snapshot(ctx, false)
		for _, source := range s.Sources {
			if source.ReadState != inventory.Fresh {
				t.Logf("source %s: %s %s", source.ID, source.ReadState, source.LastError)
			}
		}
		t.Logf("status read=%s reason=%s current=%+v", status.ReadState, status.Reason, status.Current)
		root, _, e := (ownership.SandboxStore{}).Load()
		if e != nil || root == nil {
			return e
		}
		_, e = sandboxboot.Observe(ctx, *root)
		t.Logf("actual Observe: %v", e)
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

// An explicit fault gate on the already-restored dedicated VM. It cannot
// submit restore/reboot/copy or initialize a volume. Cleanup capability is
// deliberately unavailable, so both original snapshots must remain.
func TestNativeRootRestoreCleanupUnavailable(t *testing.T) {
	if os.Getenv("QS_NATIVE_ROOT_CLEANUP") != "restored-v2-20261201-r1" {
		t.Skip("fixed disposable restored v2 VM opt-in required")
	}
	read := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	text := func(path string) string { return strings.TrimSpace(string(read(path))) }
	const boot = "5efdaab6-f8b8-4164-86fb-cf98aca3edf5"
	const restoreID = "64658be88a2347247cd76b98a7bdd3735829ef1bd095c9134d2416e168b8dd38"
	const pointA = "2b6f704b4e99bcdc696f3a0f108acc5c"
	const pointB = "6d3f46e827a8f0fa800b7f80c833178d"
	if os.Geteuid() != 0 || text("/sys/class/dmi/id/product_serial") != "QS-M4-RESTORE-V2-20261201" || text("/sys/class/block/nvme0n1/device/serial") != "QS-M4-RESTORE-V2-ROO" || text("/proc/sys/kernel/random/boot_id") != boot {
		t.Fatal("dedicated restored VM fence failed")
	}
	root, _, e := (ownership.SandboxStore{}).Load()
	if e != nil || root == nil || root.Volume.UUID != "syuK1e-E38R-fQkE-FldB-7P34-5vYv-p5A9O2" || root.Volume.FSUUID != "f535d239-e012-42f5-9c50-a857fba6bc1f" || root.ObservedBootID != boot {
		t.Fatal("original restored root required", e)
	}
	intent, _, e := (sandboxboot.RestoreStore{}).Load()
	if e != nil || intent == nil || intent.TaskID != restoreID || intent.PointID != pointA || intent.Phase != "copied" || intent.WriteBootID != boot {
		t.Fatal("exact completed offline copy required", e)
	}
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	original, e := tasks.Peek(restoreID)
	if e != nil || original.State != execution.AwaitingReboot || !sandboxboot.MatchesRestoreTask(original, *intent) {
		t.Fatal("exact original waiting task required", e)
	}
	s := NewRootService(reader, tasks, freeze.Native{Guard: "/tmp/qs-f3f-deliberately-missing-cleanup-guard"})
	if _, e = os.Lstat("/tmp/qs-f3f-deliberately-missing-cleanup-guard"); !os.IsNotExist(e) {
		t.Fatal("fault path must be absent")
	}
	before, _, e := s.owner.load()
	if e != nil || len(before.Records) != 2 {
		t.Fatal("two retained original points required", e)
	}
	var sibling SystemPoint
	for _, p := range before.Records {
		if p.Point.ID == pointB {
			sibling = p
		}
		if p.Deletion != nil || p.Restoration != nil || p.Point.State != "available" {
			t.Fatal("unmodified original point required")
		}
	}
	if sibling.Point.ID != pointB {
		t.Fatal("sibling missing")
	}
	rootBytes := read(ownership.SandboxPath)
	enableHash := sha256.Sum256(read(filepath.Join(sandboxboot.BaseControl, "tasks", root.TaskID+".json")))
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if e = s.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	failed, e := tasks.Peek(restoreID)
	if e != nil || failed.State != "failed" {
		t.Fatal("original task must preserve partial failure", e)
	}
	var result RootRestoreResult
	if e = json.Unmarshal(failed.Response, &result); e != nil || result.RestoreState != "verified" || result.CleanupState != "pending" || result.Observation == nil || result.Observation.BootID != boot {
		t.Fatal("verified actual root fact lost", e)
	}
	intent, _, e = (sandboxboot.RestoreStore{}).Load()
	if e != nil || intent.Phase != "cleanup-pending" || intent.TaskID != restoreID {
		t.Fatal("cleanup must stay pending", e)
	}
	if e = sandboxboot.CheckNoPendingRestore(); e == nil {
		t.Fatal("other sandbox mutations not blocked")
	}
	failedBytes := read(filepath.Join(sandboxboot.BaseControl, "tasks", restoreID+".json"))
	for i := 0; i < 2; i++ {
		if e = s.Reconcile(ctx); e != nil {
			t.Fatal("observation-only repeat", e)
		}
	}
	if !reflect.DeepEqual(failedBytes, read(filepath.Join(sandboxboot.BaseControl, "tasks", restoreID+".json"))) || !reflect.DeepEqual(rootBytes, read(ownership.SandboxPath)) {
		t.Fatal("repeat changed original task/root")
	}
	after, _, e := s.owner.load()
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range after.Records {
		if p.Point.ID == pointB && !reflect.DeepEqual(p, sibling) {
			t.Fatal("sibling history changed")
		}
		if p.Point.ID == pointA && (p.Restoration == nil || p.Restoration.State != "cleanup-pending" || p.Restoration.TaskID != restoreID || p.Deletion != nil || p.Point.State != "available") {
			t.Fatal("selected point must remain protected and not restorable")
		}
		if _, e = observeRootPoint(reader.Snapshot(ctx, true), *root, p.Point.ID, p.SnapshotUUID); e != nil {
			t.Fatal("retained snapshot not verified", e)
		}
	}
	if text("/root/qs-f3-v2-version") != "version-a" || text("/mnt/f3-v2-independent/f3-independent") != "independent-latest" || text("/proc/sys/kernel/random/boot_id") != boot {
		t.Fatal("root/independent data or boot changed")
	}
	if sha256.Sum256(read(filepath.Join(sandboxboot.BaseControl, "tasks", root.TaskID+".json"))) != enableHash {
		t.Fatal("enable history rewritten")
	}
	view := projectRootPoints(ctx, root.Volume.ID, after.Records, *root, inventory.Snapshot{}, os.ErrNotExist, nil)
	for _, p := range view {
		if p.ID == pointA && p.State != "used" {
			t.Fatal("partially cleaned point exposed as restorable")
		}
	}
	// This report contains no signed plan, session, token or credentials.
	proof := map[string]any{"taskId": restoreID, "bootId": boot, "pointId": pointA, "originalTaskState": failed.State, "restoreState": result.RestoreState, "cleanupState": intent.Phase, "enableTaskSHA256": hex.EncodeToString(enableHash[:]), "retainedPoints": len(after.Records), "reconcileCalls": 3, "restoreSubmissions": 0, "cleanupSubmissions": 0, "rebootRequests": 0}
	b, _ := json.Marshal(proof)
	t.Log(string(b))
}
