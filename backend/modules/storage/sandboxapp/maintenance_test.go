package sandboxapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type maintenanceRuntimeFixture struct {
	*activationFixture
	service            Service
	maintenanceReboots atomic.Int32
	ordered            atomic.Bool
	rebootError        error
	checkCalls         atomic.Int32
	check              func(int32) error
}

func (f *maintenanceRuntimeFixture) CheckMaintenance(context.Context, ownership.SandboxRoot) error {
	count := f.checkCalls.Add(1)
	if f.check != nil {
		return f.check(count)
	}
	return nil
}
func (f *maintenanceRuntimeFixture) CheckSnapshot(context.Context, inventory.Snapshot, inventory.Resource, inventory.Resource) (string, error) {
	return strings.Repeat("a", 64), nil
}
func (f *maintenanceRuntimeFixture) Reboot(ctx context.Context) error {
	r, _, err := f.service.Maintenances.Load()
	if err != nil {
		return err
	}
	if r == nil {
		return errors.New("intent missing before reboot")
	}
	task, err := f.service.Tasks.Peek(r.TaskID)
	if err != nil {
		return err
	}
	f.ordered.Store(!lease.Held(ctx) && r.Phase == "armed" && task.State == execution.AwaitingReboot)
	f.maintenanceReboots.Add(1)
	return f.rebootError
}
func maintenanceServiceFixture(t *testing.T) (Service, inventory.Snapshot, *maintenanceRuntimeFixture, execution.Task) {
	t.Helper()
	n, s, f, task := succeededRootFixture(t)
	dir := filepath.Dir(n.Ownership.Path)
	n.Maintenances = sandboxboot.MaintenanceStore{Path: filepath.Join(dir, "root-maintenance.json")}
	n.RootRestores = sandboxboot.RestoreStore{Path: filepath.Join(dir, "root-restore.json")}
	n.RootPointsPath = filepath.Join(dir, "root-points.json")
	root, _, err := n.Roots.Load()
	if err != nil {
		t.Fatal(err)
	}
	s.RootSandboxTask = root.TaskID
	s.Sources = append(s.Sources, inventory.Source{ID: "root-sandbox", ReadState: inventory.Fresh})
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.ID != "lv:"+root.Volume.UUID && r.ID != "fs:root" {
			continue
		}
		r.CurrentPath = "/dev/dm-3"
		r.Details["rootSandboxClaim"], r.Details["rootSandboxTask"], r.Details["rootSandboxPhase"] = root.Volume.ID, root.TaskID, "active"
		r.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
		if r.Identity.Key == "" {
			r.Identity.Key = r.ID
		}
	}
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(dir, "tasks"))
	runtime := &maintenanceRuntimeFixture{activationFixture: f, service: n}
	n.Preparation = runtime
	runtime.service = n
	return n, s, runtime, task
}
func waitMaintenanceReboot(t *testing.T, f *maintenanceRuntimeFixture, count int32) {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if f.maintenanceReboots.Load() == count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("maintenance reboot not requested")
}
func maintenanceSnapshotPhase(s inventory.Snapshot, phase string, mounted bool) inventory.Snapshot {
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.ID != "lv:volume1" && r.ID != "fs:root" {
			continue
		}
		r.Details["rootSandboxPhase"] = phase
		r.Mounts = nil
		if mounted {
			r.Mounts = []string{"/ext_overlay"}
		}
	}
	return s
}
func TestMaintenanceExitAndReenterRetainOriginalOwnerAndOnlyObserveAfterRestart(t *testing.T) {
	n, s, f, original := maintenanceServiceFixture(t)
	originalPath := filepath.Join(filepath.Dir(n.Ownership.Path), "tasks", original.ID+".json")
	beforeOriginal, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	root, rootBefore, err := n.Roots.Load()
	if err != nil {
		t.Fatal(err)
	}
	view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	_, rootAfter, _ := n.Roots.Load()
	if !bytes.Equal(rootBefore, rootAfter) {
		t.Fatal("preflight changed root")
	}
	if _, _, err = n.Maintenances.Load(); err != nil {
		t.Fatal(err)
	}
	for _, ack := range []bool{false, true} {
		typed := "wrong"
		if !ack {
			typed = view.Confirmation
		}
		if _, err = n.ApplyMaintenance(context.Background(), view.Plan, "exit-confirm", typed, ack, true); err == nil {
			t.Fatal("missing confirmation accepted")
		}
	}
	job, err := n.ApplyMaintenance(context.Background(), view.Plan, "exit-original", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f, 1)
	if job.State != execution.AwaitingReboot || !f.ordered.Load() {
		t.Fatal(job.State, "durability before reboot", f.ordered.Load())
	}
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal("same boot should wait", err)
	}
	if current, _ := n.Tasks.Peek(job.ID); current.State != execution.AwaitingReboot {
		t.Fatal("same boot marked success")
	}
	if again, e := n.ApplyMaintenance(context.Background(), view.Plan, "exit-original", view.Confirmation, true, true); e != nil || again.ID != job.ID || f.maintenanceReboots.Load() != 1 {
		t.Fatal("known key replayed", e)
	}
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	s = maintenanceSnapshotPhase(s, "exited", false)
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	finished, _ := n.Tasks.Peek(job.ID)
	current, _, _ := n.Roots.Load()
	if finished.State != "succeeded" || current.Phase != "exited" || current.TaskID != original.ID || current.Volume != root.Volume || current.ObservedBootID != "55555555-5555-4555-8555-555555555555" {
		t.Fatal(finished, current)
	}
	beforeStatus, _ := os.ReadFile(originalPath)
	if status := n.Status(context.Background()); status.State != "stopped" || status.Maintenance == nil || status.Maintenance.TaskID != job.ID || status.ReenterReason != "" {
		t.Fatal("verified exit not projected", status)
	}
	if stopped, exitID, e := n.StoppedRoot(context.Background()); e != nil || stopped != *current || exitID != job.ID {
		t.Fatal("narrow stopped owner rejected verified original exit", e)
	}
	// The completed historical task alone grants no permission if the actual
	// original root is mounted or a different consumer has acquired it.
	for _, mode := range []string{"mounted", "consumer", "same-before-boot"} {
		changed := n
		frame := maintenanceSnapshotPhase(s, "exited", mode == "mounted")
		if mode == "consumer" {
			for i := range frame.Resources {
				if frame.Resources[i].ID == "fs:root" {
					frame.Resources[i].Consumers = []inventory.Consumer{{ID: "app:other"}}
				}
			}
		}
		changed.Reader = reader{frame}
		if mode == "same-before-boot" {
			changed.Files = files{"/proc/sys/kernel/random/boot_id": root.ObservedBootID, "/proc/self/mountinfo": n.Files.(files)["/proc/self/mountinfo"]}
		}
		if _, _, e := changed.StoppedRoot(context.Background()); e == nil {
			t.Fatal("stopped owner accepted changed actual facts", mode)
		}
		// Frame shares resource details with s; restore the fixture facts.
		s = maintenanceSnapshotPhase(s, "exited", false)
		for i := range s.Resources {
			if s.Resources[i].ID == "fs:root" {
				s.Resources[i].Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
			}
		}
	}
	n.Reader = reader{s}
	afterStatus, _ := os.ReadFile(originalPath)
	if !bytes.Equal(beforeStatus, afterStatus) {
		t.Fatal("GET changed history")
	}
	view, err = n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reenter", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err = n.ApplyMaintenance(context.Background(), view.Plan, "reenter-original", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f, 2)
	if job.State != execution.AwaitingReboot {
		t.Fatal(job)
	}
	// The existing immutable verifier records the actual new managed root.
	current, raw, _ := n.Roots.Load()
	current.ObservedBootID = "66666666-6666-4666-8666-666666666666"
	if _, err = n.Roots.Save(*current, raw); err != nil {
		t.Fatal(err)
	}
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = current.ObservedBootID
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 253:3 / /ext_overlay rw - ext4 /dev/dm-3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
	s = maintenanceSnapshotPhase(s, "active", true)
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	f.observation.BootID = current.ObservedBootID
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	finished, _ = n.Tasks.Peek(job.ID)
	if finished.State != "succeeded" {
		t.Fatal(finished)
	}
	for i := 0; i < 3; i++ {
		if err = n.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	afterOriginal, err := os.ReadFile(originalPath)
	if err != nil || !bytes.Equal(beforeOriginal, afterOriginal) || f.initializations.Load() != 1 || f.maintenanceReboots.Load() != 2 {
		t.Fatal("owner/history/initialization changed", err)
	}
}

func TestMaintenanceAdmissionRejectsWrongBootOwnerAndGenericActions(t *testing.T) {
	for _, mode := range []string{"valid", "permission", "reset", "commit", "target", "stale", "root-claim", "filesystem", "boot", "freeze", "other-owner"} {
		t.Run(mode, func(t *testing.T) {
			n, s, _, _ := maintenanceServiceFixture(t)
			d := MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}
			allowed := true
			switch mode {
			case "permission":
				allowed = false
			case "reset", "commit":
				d.Action = mode
			case "target":
				d.ResourceID = "lv:other"
			case "stale":
				s.Sources[0].ReadState = inventory.Stale
			case "root-claim":
				s.Resources[3].Details["rootSandboxTask"] = "other"
			case "filesystem":
				s.Resources[len(s.Resources)-1].Identity.UUID = "other"
			case "boot":
				n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "77777777-7777-4777-8777-777777777777"
			case "freeze":
				s.Resources[3].Details["recoveryFreezeState"] = "held"
			case "other-owner":
				s.Resources[3].Owner = "incus"
			}
			n.Reader = reader{s}
			n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			_, err := n.PreflightMaintenance(context.Background(), d, allowed)
			if (err == nil) != (mode == "valid") {
				t.Fatal(mode, err)
			}
			if _, err = os.Stat(n.Maintenances.Path); !os.IsNotExist(err) {
				t.Fatal("preflight wrote maintenance", err)
			}
		})
	}
}

func TestMaintenanceConcurrentSameKeyAndRestartReturnOnlyAcceptedTask(t *testing.T) {
	n, _, f, _ := maintenanceServiceFixture(t)
	preview, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, e := n.ApplyMaintenance(context.Background(), preview.Plan, "concurrent-original", preview.Confirmation, true, true)
			if e != nil {
				t.Error(e)
				return
			}
			ids <- job.ID
		}()
	}
	wg.Wait()
	close(ids)
	id := ""
	for got := range ids {
		if id != "" && got != id {
			t.Fatal("duplicate acceptance")
		}
		id = got
	}
	job := waitStartTask(t, n, id)
	waitMaintenanceReboot(t, f, 1)
	if job.State != execution.AwaitingReboot {
		t.Fatal(job)
	}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	for i := 0; i < 3; i++ {
		again, e := n.ApplyMaintenance(context.Background(), preview.Plan, "concurrent-original", preview.Confirmation, true, true)
		if e != nil || again.ID != id {
			t.Fatal("restart lost original", e)
		}
	}
	if f.maintenanceReboots.Load() != 1 {
		t.Fatal("reboot replayed")
	}
}

func TestMaintenancePartialControlPersistenceStopsWithoutRebootOrRollback(t *testing.T) {
	n, _, f, original := maintenanceServiceFixture(t)
	dir := filepath.Dir(n.Maintenances.Path)
	defer os.Chmod(dir, 0700)
	f.check = func(call int32) error {
		if call == 3 {
			return os.Chmod(dir, 0500)
		}
		return nil
	}
	preview, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err := n.ApplyMaintenance(context.Background(), preview.Plan, "partial-control-original", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = waitStartTask(t, n, job.ID)
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, rootRaw, err := n.Roots.Load()
	if err != nil {
		t.Fatal(err)
	}
	intent, intentRaw, err := n.Maintenances.Load()
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "failed" || root.Phase != "exited" || root.TaskID != original.ID || intent.Phase != "requested" || f.maintenanceReboots.Load() != 0 {
		t.Fatal("partial control falsely completed or rolled back", job, intent, root)
	}
	for i := 0; i < 3; i++ {
		if err = n.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	_, afterRoot, _ := n.Roots.Load()
	_, afterIntent, _ := n.Maintenances.Load()
	if !bytes.Equal(rootRaw, afterRoot) || !bytes.Equal(intentRaw, afterIntent) || f.maintenanceReboots.Load() != 0 {
		t.Fatal("partial acceptance replayed")
	}
}

func TestMaintenanceUnknownRebootAndUnknownNewBootNeverInventSuccess(t *testing.T) {
	n, s, f, _ := maintenanceServiceFixture(t)
	f.rebootError = errors.New("acceptance unknown")
	preview, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err := n.ApplyMaintenance(context.Background(), preview.Plan, "unknown-reboot-original", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f, 1)
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if current, _ := n.Tasks.Peek(job.ID); current.State != execution.AwaitingReboot {
		t.Fatal("same boot invented success")
	}
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	s = maintenanceSnapshotPhase(s, "exited", false)
	s.Sources[0].ReadState = inventory.Stale
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	_, beforeRoot, _ := n.Roots.Load()
	_, beforeIntent, _ := n.Maintenances.Load()
	if err = n.Reconcile(context.Background()); err == nil {
		t.Fatal("unknown facts accepted")
	}
	_, afterRoot, _ := n.Roots.Load()
	_, afterIntent, _ := n.Maintenances.Load()
	if current, _ := n.Tasks.Peek(job.ID); current.State != execution.AwaitingReboot || !bytes.Equal(beforeRoot, afterRoot) || !bytes.Equal(beforeIntent, afterIntent) || f.maintenanceReboots.Load() != 1 {
		t.Fatal("unknown boot mutated result")
	}
}

func TestMaintenancePendingFreezeIsRejectedBeforeForcedCollection(t *testing.T) {
	n, _, _, _ := maintenanceServiceFixture(t)
	root, _, err := n.Roots.Load()
	if err != nil {
		t.Fatal(err)
	}
	record := map[string]any{"point": map[string]string{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "owner": "system", "sourceId": root.Volume.ID, "scope": "root_overlay", "state": "preparing"}, "root": map[string]string{"taskId": root.TaskID}, "pool": root.Pool, "volume": root.Volume, "freezeState": "held"}
	raw, _ := json.Marshal(map[string]any{"version": 1, "records": []any{record}})
	if err = os.WriteFile(n.RootPointsPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	count := &maintenanceCountingReader{Reader: n.Reader}
	n.Reader = count
	_, err = n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}, true)
	if err == nil || count.calls.Load() != 0 {
		t.Fatal("probed frozen origin", err, count.calls.Load())
	}
}

func TestPendingPointDeletionPausesOtherRootChangesWithoutForgingFreeze(t *testing.T) {
	for _, state := range []string{"pending", "unknown", "done", "retained", "invalid-done"} {
		t.Run(state, func(t *testing.T) {
			n, _, _, _ := maintenanceServiceFixture(t)
			root, _, err := n.Roots.Load()
			if err != nil {
				t.Fatal(err)
			}
			pointState, deletionState := "unverified", state
			if state == "done" {
				pointState = "deleted"
			}
			if state == "invalid-done" {
				deletionState = "done"
			}
			record := map[string]any{"point": map[string]string{"id": strings.Repeat("c", 32), "owner": "system", "sourceId": root.Volume.ID, "scope": "root_overlay", "state": pointState}, "pool": root.Pool, "volume": root.Volume, "root": map[string]string{"taskId": root.TaskID}, "snapshotUuid": "snapshot-one", "freezeState": "released", "deletion": map[string]string{"taskId": strings.Repeat("e", 64), "state": deletionState}}
			raw, _ := json.Marshal(map[string]any{"version": 1, "records": []any{record}})
			if err = os.WriteFile(n.RootPointsPath, raw, 0600); err != nil {
				t.Fatal(err)
			}
			err = n.maintenancePointReadiness(*root)
			if (err == nil) != (state == "done" || state == "retained") {
				t.Fatal(state, err)
			}
			after, _ := os.ReadFile(n.RootPointsPath)
			if !bytes.Equal(raw, after) {
				t.Fatal("readiness changed point history")
			}
		})
	}
}

type maintenanceCountingReader struct {
	Reader
	calls atomic.Int32
}

func (r *maintenanceCountingReader) Snapshot(ctx context.Context, force bool) inventory.Snapshot {
	r.calls.Add(1)
	return r.Reader.Snapshot(ctx, force)
}
