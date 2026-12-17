package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type resetRuntimeFixture struct {
	*maintenanceRuntimeFixture
	binding        sandboxboot.ResetBinding
	checks         int
	changeAt       int
	unavailable    bool
	mountFailureAt int
	changeMountAt  int
}

func (f *resetRuntimeFixture) InspectResetMount(context.Context, ownership.SandboxRoot) (sandboxboot.ResetMountConfig, error) {
	if f.mountFailureAt > 0 && f.checks == f.mountFailureAt {
		return sandboxboot.ResetMountConfig{}, errors.New("ROOT_RESET_MOUNT_CONFIG_CHANGED: 当前不执行重置")
	}
	return f.binding.MountConfig, nil
}

func (f *resetRuntimeFixture) CheckReset(context.Context, ownership.SandboxRoot) error {
	if f.unavailable {
		return errors.New("SANDBOX_RESET_BOOT_PROTOCOL_UNAVAILABLE")
	}
	return nil
}
func (f *resetRuntimeFixture) InspectReset(ctx context.Context, root ownership.SandboxRoot) (sandboxboot.ResetBinding, error) {
	if err := f.CheckReset(ctx, root); err != nil {
		return sandboxboot.ResetBinding{}, err
	}
	f.checks++
	if _, err := f.InspectResetMount(ctx, root); err != nil {
		return sandboxboot.ResetBinding{}, err
	}
	value := f.binding
	if f.changeMountAt > 0 && f.checks == f.changeMountAt {
		value.MountConfig.SHA256 = strings.Repeat("f", 64)
	}
	if f.changeAt > 0 && f.checks == f.changeAt {
		value.Base.Digest = strings.Repeat("e", 64)
	}
	return value, nil
}

func resetServiceFixture(t *testing.T) (Service, inventory.Snapshot, *resetRuntimeFixture) {
	t.Helper()
	n, s, f, _ := maintenanceServiceFixture(t)
	root, _, _ := n.Roots.Load()
	runtime := &resetRuntimeFixture{maintenanceRuntimeFixture: f, binding: sandboxboot.ResetBinding{MountConfig: sandboxboot.ResetMountConfig{Version: 1, SHA256: strings.Repeat("e", 64)}, Base: sandboxboot.BaseIdentity{Version: 1, FirmwareID: root.FirmwareID, BaseUUID: root.BaseUUID, Digest: strings.Repeat("a", 64), Objects: 1, Bytes: 10}, Runtime: sandboxboot.RuntimeIdentity{Protocol: sandboxboot.RuntimeProtocol, BackendSHA256: strings.Repeat("a", 64), GuardSHA256: strings.Repeat("b", 64), ServiceSHA256: strings.Repeat("c", 64), WebSHA256: strings.Repeat("d", 64)}}}
	n.Preparation = runtime
	return n, s, runtime
}

// This fixture writes only the external journal as the immutable owner would.
// It is not an offline filesystem/VM reset proof; those require C2 acceptance.
func fixtureResetEffect(t *testing.T, n Service, phase string) {
	t.Helper()
	r, raw, err := n.Maintenances.Load()
	if err != nil {
		t.Fatal(err)
	}
	r.Reset.Phase = "writing"
	r.Reset.BootID = "55555555-5555-4555-8555-555555555555"
	if err = json.Unmarshal([]byte(`{"objects":3,"removedObjects":0,"manifestSHA256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}`), &r.Reset.Progress); err != nil {
		t.Fatal(err)
	}
	raw, err = n.Maintenances.Save(*r, raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Reset.Phase = phase
	if phase == "prepared" {
		r.Reset.Progress.RemovedObjects = 3
	}
	if _, err = n.Maintenances.Save(*r, raw); err != nil {
		t.Fatal(err)
	}
}

func TestResetWorkflowPreservesStableRootUntilActualNewBootAndNeverInitializesOrReplays(t *testing.T) {
	n, s, f := resetServiceFixture(t)
	root, rootRaw, _ := n.Roots.Load()
	_, registryRaw, _ := n.Ownership.Load()
	original, _ := n.Tasks.Peek(root.TaskID)
	originalRaw, _ := json.Marshal(original)
	view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reset", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if view.Confirmation != "重置沙箱并重启" || !strings.Contains(view.Impact, "已有恢复点保留") {
		t.Fatal(view)
	}
	if _, raw, _ := n.Roots.Load(); string(raw) != string(rootRaw) {
		t.Fatal("review mutated root")
	}
	job, err := n.ApplyMaintenance(context.Background(), view.Plan, "reset-original", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f.maintenanceRuntimeFixture, 1)
	if job.State != execution.AwaitingReboot || !f.ordered.Load() {
		t.Fatal(job)
	}
	if _, raw, _ := n.Roots.Load(); string(raw) != string(rootRaw) {
		t.Fatal("arm changed root owner or contents/control")
	}
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if job, _ = n.Tasks.Peek(job.ID); job.State != execution.AwaitingReboot {
		t.Fatal("same boot invented reset")
	}
	fixtureResetEffect(t, n, "prepared")
	current, raw, _ := n.Roots.Load()
	current.ObservedBootID = "55555555-5555-4555-8555-555555555555"
	if _, err = n.Roots.Save(*current, raw); err != nil {
		t.Fatal(err)
	}
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = current.ObservedBootID
	f.observation.BootID = current.ObservedBootID
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	finished, err := n.Tasks.Peek(job.ID)
	if err != nil || finished.State != "succeeded" {
		t.Fatal(finished, err)
	}
	for i := 0; i < 3; i++ {
		if err = n.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := n.Tasks.Peek(root.TaskID)
	afterRaw, _ := json.Marshal(after)
	if string(afterRaw) != string(originalRaw) || f.initializations.Load() != 1 || f.maintenanceReboots.Load() != 1 {
		t.Fatal("reset rebound owner, formatted or replayed")
	}
	if _, raw, _ := n.Ownership.Load(); string(raw) != string(registryRaw) {
		t.Fatal("reset changed volume/FS registry")
	}
	if status := n.Status(context.Background()); status.State != "running" || status.Association.TaskID != root.TaskID || status.Maintenance.TaskID != job.ID {
		t.Fatal(status)
	}
	if again, e := n.ApplyMaintenance(context.Background(), view.Plan, "reset-original", view.Confirmation, true, true); e != nil || again.ID != job.ID || f.maintenanceReboots.Load() != 1 {
		t.Fatal("same key replayed", e)
	}
	// A later ordinary boot must not clear again or rewrite the completed
	// reset certificate. A base fallback must not rebind the original owner.
	certificate, certificateRaw, _ := n.Maintenances.Load()
	laterBoot := "66666666-6666-4666-8666-666666666666"
	current, raw, _ = n.Roots.Load()
	current.ObservedBootID = laterBoot
	if _, err = n.Roots.Save(*current, raw); err != nil {
		t.Fatal(err)
	}
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = laterBoot
	f.observation.BootID = laterBoot
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status := n.Status(context.Background()); status.State != "running" || status.Association.TaskID != root.TaskID {
		t.Fatal("ordinary later boot lost the original owner", status)
	}
	_, rootBeforeFallback, _ := n.Roots.Load()
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	n.Reader = reader{maintenanceSnapshotPhase(s, "active", false)}
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status := n.Status(context.Background()); status.State != "unknown" || status.Association.TaskID != root.TaskID {
		t.Fatal("later base fallback invented a reusable root", status)
	}
	_, afterCertificateRaw, _ := n.Maintenances.Load()
	_, afterRootRaw, _ := n.Roots.Load()
	if string(certificateRaw) != string(afterCertificateRaw) || string(rootBeforeFallback) != string(afterRootRaw) || certificate.ObservedBootID == laterBoot || f.maintenanceReboots.Load() != 1 {
		t.Fatal("later boot rewrote result, rebound owner or repeated reset")
	}
}

func TestResetPartialNewBootRemainsQueryOnlyAndCannotRebindOriginalRoot(t *testing.T) {
	n, s, f := resetServiceFixture(t)
	root, rootRaw, _ := n.Roots.Load()
	view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reset", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err := n.ApplyMaintenance(context.Background(), view.Plan, "reset-interrupted-original", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f.maintenanceRuntimeFixture, 1)
	fixtureResetEffect(t, n, "interrupted")
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	s = maintenanceSnapshotPhase(s, "active", false)
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	failed, _ := n.Tasks.Peek(job.ID)
	if failed.State != "failed" {
		t.Fatal(failed)
	}
	for i := 0; i < 3; i++ {
		if err = n.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if _, raw, _ := n.Roots.Load(); string(raw) != string(rootRaw) {
		t.Fatal("partial reset rewrote control/original owner")
	}
	status := n.Status(context.Background())
	if status.State != "unknown" || status.Association.TaskID != root.TaskID || status.Maintenance.TaskID != job.ID {
		t.Fatal(status)
	}
	if _, err = n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reset", ResourceID: "lv:volume1"}, true); err == nil {
		t.Fatal("new task bypassed incomplete reset")
	}
	if f.initializations.Load() != 1 || f.maintenanceReboots.Load() != 1 {
		t.Fatal("partial reset formatted or rebooted again")
	}
}

func TestResetRejectsCapabilityHeadroomAndChangedBindingWithoutRootMutation(t *testing.T) {
	for _, mode := range []string{"old-capability", "headroom", "base-changed-before-arm"} {
		t.Run(mode, func(t *testing.T) {
			n, s, f := resetServiceFixture(t)
			_, raw, _ := n.Roots.Load()
			if mode == "old-capability" {
				f.unavailable = true
			}
			if mode == "headroom" {
				for i := range s.Resources {
					if s.Resources[i].Kind == "thin-pool" {
						s.Resources[i].Details["thinDataUsedBlocks"] = "8191"
					}
				}
				n.Reader = reader{s}
				n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			}
			if mode == "base-changed-before-arm" {
				f.changeAt = 3
			}
			view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reset", ResourceID: "lv:volume1"}, true)
			if mode == "base-changed-before-arm" {
				if err != nil {
					t.Fatal(err)
				}
				job, e := n.ApplyMaintenance(context.Background(), view.Plan, "reset-guarded-original", view.Confirmation, true, true)
				if e != nil {
					t.Fatal(e)
				}
				job = waitStartTask(t, n, job.ID)
				if job.State != "failed" || f.maintenanceReboots.Load() != 0 {
					t.Fatal("changed binding requested reboot", job)
				}
			} else if err == nil {
				t.Fatal("unsafe reset admitted", mode)
			}
			if _, after, _ := n.Roots.Load(); string(after) != string(raw) {
				t.Fatal("rejected reset modified root")
			}
			if _, err = os.Stat(n.RootPointsPath); !os.IsNotExist(err) {
				t.Fatal("reset synthesized a recovery point", err)
			}
		})
	}
}

func TestResetRejectedBeforeImmutableOwnerCanReconcileOriginalTaskWithoutRootWrite(t *testing.T) {
	n, s, f := resetServiceFixture(t)
	_, rootRaw, _ := n.Roots.Load()
	view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reset", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err := n.ApplyMaintenance(context.Background(), view.Plan, "reset-pre-root-rejected-original", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f.maintenanceRuntimeFixture, 1)
	// Audit/control qualification may stop Prepare before an effect owner
	// exists. No writing phase was persisted, so no deletion was admitted.
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	n.Reader = reader{maintenanceSnapshotPhase(s, "active", false)}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, _ := n.Tasks.Peek(job.ID)
	intent, raw, _ := n.Maintenances.Load()
	if result.State != "failed" || intent.Phase != "failed" || intent.Reset.Phase != "rejected" || intent.Reset.BootID != intent.ObservedBootID {
		t.Fatal("unstarted reset remained pending or invented success", result, intent)
	}
	if _, after, _ := n.Roots.Load(); string(after) != string(rootRaw) {
		t.Fatal("failed pre-root gate mutated the root control")
	}
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, after, _ := n.Maintenances.Load(); string(after) != string(raw) || f.maintenanceReboots.Load() != 1 {
		t.Fatal("failure observation replayed the request")
	}
}

func TestResetMountConfigFailureOrChangeStopsBeforeEffectAndKeepsOriginalRoot(t *testing.T) {
	for _, mode := range []string{"preflight-difference", "missing-proof", "after-confirm", "before-arm", "binding-changed"} {
		t.Run(mode, func(t *testing.T) {
			n, _, f := resetServiceFixture(t)
			root, rootRaw, _ := n.Roots.Load()
			_, registryRaw, _ := n.Ownership.Load()
			original, _ := n.Tasks.Peek(root.TaskID)
			originalRaw, _ := json.Marshal(original)
			switch mode {
			case "preflight-difference":
				f.mountFailureAt = 1
			case "missing-proof":
				f.binding.MountConfig = sandboxboot.ResetMountConfig{}
			case "after-confirm":
				f.mountFailureAt = 2
			case "before-arm":
				f.mountFailureAt = 3
			case "binding-changed":
				f.changeMountAt = 3
			}
			preview, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "reset", ResourceID: "lv:volume1"}, true)
			if mode == "preflight-difference" || mode == "missing-proof" {
				if err == nil {
					t.Fatal("unqualified config produced a plan")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				job, err := n.ApplyMaintenance(context.Background(), preview.Plan, "reset-config-original", preview.Confirmation, true, true)
				if err != nil {
					t.Fatal(err)
				}
				job = waitStartTask(t, n, job.ID)
				if job.State != "failed" {
					t.Fatal("changed config requested boot", job)
				}
				if again, e := n.ApplyMaintenance(context.Background(), preview.Plan, "reset-config-original", preview.Confirmation, true, true); e != nil || again.ID != job.ID {
					t.Fatal("original key did not retain failure", e)
				}
			}
			if _, raw, _ := n.Roots.Load(); string(raw) != string(rootRaw) {
				t.Fatal("config rejection changed root")
			}
			if _, raw, _ := n.Ownership.Load(); string(raw) != string(registryRaw) {
				t.Fatal("config rejection changed volume registry")
			}
			after, _ := n.Tasks.Peek(root.TaskID)
			afterRaw, _ := json.Marshal(after)
			if string(originalRaw) != string(afterRaw) || f.maintenanceReboots.Load() != 0 || f.initializations.Load() != 1 {
				t.Fatal("config rejection rebound owner, initialized or rebooted")
			}
		})
	}
}
