package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type commitRuntimeFixture struct {
	*maintenanceRuntimeFixture
	binding          sandboxboot.CommitBinding
	checks, changeAt int
	unavailable      bool
}

func (f *commitRuntimeFixture) CheckCommit(context.Context, ownership.SandboxRoot) error {
	if f.unavailable {
		return errors.New("ROOT_COMMIT_BOOT_UNAVAILABLE")
	}
	return nil
}
func (f *commitRuntimeFixture) InspectCommit(ctx context.Context, root ownership.SandboxRoot) (sandboxboot.CommitBinding, error) {
	if e := f.CheckCommit(ctx, root); e != nil {
		return sandboxboot.CommitBinding{}, e
	}
	f.checks++
	b := f.binding
	if f.changeAt > 0 && f.checks == f.changeAt {
		b.CurrentFstabSHA256 = strings.Repeat("f", 64)
	}
	return b, nil
}
func commitServiceFixture(t *testing.T) (Service, inventory.Snapshot, *commitRuntimeFixture) {
	t.Helper()
	n, s, reset := resetServiceFixture(t)
	f := &commitRuntimeFixture{maintenanceRuntimeFixture: reset.maintenanceRuntimeFixture, binding: sandboxboot.CommitBinding{Base: reset.binding.Base, Runtime: reset.binding.Runtime, CurrentFstabSHA256: reset.binding.MountConfig.SHA256}}
	n.Preparation = f
	return n, s, f
}

// Journal fixture only. Native filesystem effects and boot proof require D3.
func fixtureCommitEffect(t *testing.T, n Service, last string, result sandboxboot.BaseIdentity) {
	t.Helper()
	r, raw, e := n.Maintenances.Load()
	if e != nil {
		t.Fatal(e)
	}
	for _, phase := range []string{"staging", "writing", "base-verified", "clearing", "prepared"} {
		r.Commit.Phase = phase
		r.Commit.BootID = "55555555-5555-4555-8555-555555555555"
		if phase == "writing" {
			r.Commit.Progress = &sandboxboot.RootCommitProgress{SourceSHA256: strings.Repeat("8", 64), TargetSHA256: strings.Repeat("6", 64), Objects: uint64(result.Objects)}
		}
		if phase == "base-verified" {
			r.Commit.Progress.ResultBase = &result
			r.Commit.Progress.VerifiedObjects = uint64(result.Objects)
		}
		if phase == "clearing" {
			if e = json.Unmarshal([]byte(`{"objects":3,"removedObjects":0,"manifestSHA256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}`), &r.Commit.Cleanup); e != nil {
				t.Fatal(e)
			}
		}
		if phase == "prepared" {
			r.Commit.Cleanup.RemovedObjects = 3
		}
		raw, e = n.Maintenances.Save(*r, raw)
		if e != nil {
			t.Fatal(phase, e)
		}
		if phase == last {
			return
		}
	}
	t.Fatal("unknown fixture phase", last)
}
func commitNewBoot(t *testing.T, n *Service, s inventory.Snapshot, f *commitRuntimeFixture, running bool) {
	t.Helper()
	boot := "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = boot
	if running {
		root, raw, e := n.Roots.Load()
		if e != nil {
			t.Fatal(e)
		}
		root.ObservedBootID = boot
		if _, e = n.Roots.Save(*root, raw); e != nil {
			t.Fatal(e)
		}
		f.observation.BootID = boot
	} else {
		n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
		s = maintenanceSnapshotPhase(s, "active", false)
	}
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
}
func TestCommitWorkflowNeedsActualNewBasisAndOriginalTaskWithoutOwnerRebinding(t *testing.T) {
	n, s, f := commitServiceFixture(t)
	root, rootRaw, _ := n.Roots.Load()
	_, registryRaw, _ := n.Ownership.Load()
	original, _ := n.Tasks.Peek(root.TaskID)
	originalRaw, _ := json.Marshal(original)
	view, e := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "commit", ResourceID: "lv:volume1"}, true)
	if e != nil {
		t.Fatal(e)
	}
	if view.Confirmation != "回写基础系统并重启" || !strings.Contains(view.Impact, "旧恢复点将保留查看") {
		t.Fatal(view)
	}
	if _, raw, _ := n.Roots.Load(); string(raw) != string(rootRaw) {
		t.Fatal("review changed root")
	}
	job, e := n.ApplyMaintenance(context.Background(), view.Plan, "commit-original", view.Confirmation, true, true)
	if e != nil {
		t.Fatal(e)
	}
	job = waitStartTask(t, n, job.ID)
	waitMaintenanceReboot(t, f.maintenanceRuntimeFixture, 1)
	if job.State != execution.AwaitingReboot || !f.ordered.Load() {
		t.Fatal(job)
	}
	if _, raw, _ := n.Roots.Load(); string(raw) != string(rootRaw) {
		t.Fatal("arm rebound original owner")
	}
	if e = n.Reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	if job, _ = n.Tasks.Peek(job.ID); job.State != execution.AwaitingReboot {
		t.Fatal("same boot invented success")
	}
	result := f.binding.Base
	result.Digest = strings.Repeat("7", 64)
	fixtureCommitEffect(t, n, "prepared", result)
	commitNewBoot(t, &n, s, f, true)
	// A staged certificate and a running root cannot replace actual-base proof.
	if e = n.Reconcile(context.Background()); e == nil {
		t.Fatal("old basis acknowledged commit")
	}
	if job, _ = n.Tasks.Peek(job.ID); job.State != execution.AwaitingReboot {
		t.Fatal("unverified basis finalized")
	}
	f.binding.Base = result
	if e = n.Reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	job, _ = n.Tasks.Peek(job.ID)
	intent, intentRaw, _ := n.Maintenances.Load()
	if job.State != "succeeded" || !sandboxboot.CommitTaskCompleted(job, *intent) {
		t.Fatal(job, intent)
	}
	status := n.Status(context.Background())
	if status.State != "running" || status.Association.TaskID != root.TaskID || status.Maintenance.TaskID != job.ID {
		t.Fatal(status)
	}
	again, e := n.ApplyMaintenance(context.Background(), view.Plan, "commit-original", view.Confirmation, true, true)
	if e != nil || again.ID != job.ID || f.maintenanceReboots.Load() != 1 {
		t.Fatal("same key replayed", e)
	}
	// Ordinary later boot only observes; the original commit proof is immutable.
	later := "66666666-6666-4666-8666-666666666666"
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = later
	current, raw, _ := n.Roots.Load()
	current.ObservedBootID = later
	if _, e = n.Roots.Save(*current, raw); e != nil {
		t.Fatal(e)
	}
	f.observation.BootID = later
	if e = n.Reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, raw, _ = n.Maintenances.Load(); string(raw) != string(intentRaw) {
		t.Fatal("later boot rewrote commit")
	}
	after, _ := n.Tasks.Peek(root.TaskID)
	afterRaw, _ := json.Marshal(after)
	if string(afterRaw) != string(originalRaw) || f.initializations.Load() != 1 || f.maintenanceReboots.Load() != 1 {
		t.Fatal("formatted, rebound or replayed")
	}
	if _, raw, _ = n.Ownership.Load(); string(raw) != string(registryRaw) {
		t.Fatal("registry changed")
	}
}
func TestCommitPartialNewBootKeepsTwoFailureFactsAndAllowsOnlyOriginalQuery(t *testing.T) {
	for _, phase := range []string{"staging", "writing", "base-verified", "clearing"} {
		t.Run(phase, func(t *testing.T) {
			n, s, f := commitServiceFixture(t)
			_, rootRaw, _ := n.Roots.Load()
			view, e := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "commit", ResourceID: "lv:volume1"}, true)
			if e != nil {
				t.Fatal(e)
			}
			job, e := n.ApplyMaintenance(context.Background(), view.Plan, "commit-partial", view.Confirmation, true, true)
			if e != nil {
				t.Fatal(e)
			}
			waitStartTask(t, n, job.ID)
			waitMaintenanceReboot(t, f.maintenanceRuntimeFixture, 1)
			result := f.binding.Base
			result.Digest = strings.Repeat("7", 64)
			fixtureCommitEffect(t, n, phase, result)
			commitNewBoot(t, &n, s, f, false)
			if e = n.Reconcile(context.Background()); e != nil {
				t.Fatal(e)
			}
			failed, _ := n.Tasks.Peek(job.ID)
			if failed.State != "failed" {
				t.Fatal(failed)
			}
			status := n.Status(context.Background())
			verified := phase == "base-verified" || phase == "clearing"
			if status.State != "unknown" || status.Maintenance.TaskID != job.ID || status.Maintenance.BaseVerified != verified || strings.Contains(status.Reason, "CLEANUP_INCOMPLETE") != verified {
				t.Fatal(status)
			}
			_, before, _ := n.Maintenances.Load()
			if e = n.Reconcile(context.Background()); e != nil {
				t.Fatal(e)
			}
			if _, after, _ := n.Maintenances.Load(); string(after) != string(before) {
				t.Fatal("failed task replayed")
			}
			if _, after, _ := n.Roots.Load(); string(after) != string(rootRaw) {
				t.Fatal("partial root rebound")
			}
			for _, action := range []string{"commit", "reset", "exit", "reenter", "release"} {
				if _, e = n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: action, ResourceID: "lv:volume1"}, true); e == nil {
					t.Fatal("partial owner bypassed", action)
				}
			}
			if f.initializations.Load() != 1 || f.maintenanceReboots.Load() != 1 {
				t.Fatal("formatted or rebooted again")
			}
		})
	}
}
func TestCommitRejectsUnavailableOrChangedBindingBeforeReboot(t *testing.T) {
	for _, mode := range []string{"old-owner", "missing-config", "after-confirm", "before-arm"} {
		t.Run(mode, func(t *testing.T) {
			n, _, f := commitServiceFixture(t)
			_, before, _ := n.Roots.Load()
			switch mode {
			case "old-owner":
				f.unavailable = true
			case "missing-config":
				f.binding.CurrentFstabSHA256 = ""
			case "after-confirm":
				f.changeAt = 2
			case "before-arm":
				f.changeAt = 3
			}
			view, e := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "commit", ResourceID: "lv:volume1"}, true)
			if mode == "old-owner" || mode == "missing-config" {
				if e == nil {
					t.Fatal("unqualified plan")
				}
			} else {
				if e != nil {
					t.Fatal(e)
				}
				job, e := n.ApplyMaintenance(context.Background(), view.Plan, "commit-guard", view.Confirmation, true, true)
				if e != nil {
					t.Fatal(e)
				}
				if job = waitStartTask(t, n, job.ID); job.State != "failed" {
					t.Fatal(job)
				}
			}
			if _, after, _ := n.Roots.Load(); string(after) != string(before) || f.maintenanceReboots.Load() != 0 {
				t.Fatal("rejected plan changed root/rebooted")
			}
		})
	}
}
