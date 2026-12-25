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
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (f *maintenanceRuntimeFixture) CheckRelease(context.Context, ownership.SandboxRoot) (string, error) {
	return strings.Repeat("c", 64), nil
}

func TestReleaseCrashCutsObserveOnlyOriginalEffectAndKeepTerminalFailureProtected(t *testing.T) {
	for _, cut := range []string{"control-present", "control-removed", "control-removed-later-boot", "terminal-failed"} {
		t.Run(cut, func(t *testing.T) {
			n, _, runtime := stoppedReleaseFixture(t)
			view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "release", ResourceID: "lv:volume1"}, true)
			if err != nil {
				t.Fatal(err)
			}
			var p maintenanceParameters
			if err = json.Unmarshal(view.Plan.Request.Parameters, &p); err != nil {
				t.Fatal(err)
			}
			w := maintenanceWork{service: n, parameters: p}
			job, err := n.Tasks.Submit(context.Background(), view.Plan, "release-crash-cut", true, []execution.Step{{Name: "persist owner intent", Run: w.intent}, {Name: "crash cut before result persistence", Run: func(ctx context.Context) error {
				if cut != "control-present" {
					_, raw, e := n.Roots.Load()
					if e != nil {
						return e
					}
					if e = lease.Run(ctx, "test fixed control effect", func() error { return n.Roots.RemoveExited(p.Root, raw) }); e != nil {
						return e
					}
				}
				return errors.New("injected persistence boundary failure")
			}}})
			if err != nil {
				t.Fatal(err)
			}
			job = waitStartTask(t, n, job.ID)
			if job.State != "failed" {
				t.Fatal(job)
			}
			if cut != "terminal-failed" {
				// Simulate process death before its terminal journal write. No
				// production resume hook executes the original control effect.
				job.State, job.Error = "running", ""
				raw, _ := json.Marshal(job)
				if err = os.WriteFile(filepath.Join(filepath.Dir(n.Ownership.Path), "tasks", job.ID+".json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if cut == "control-removed-later-boot" {
				n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "66666666-6666-4666-8666-666666666666"
			}
			n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			if err = n.Reconcile(context.Background()); (err == nil) != (cut == "control-removed" || cut == "control-removed-later-boot") {
				t.Fatal(cut, err)
			}
			observed, _ := n.Tasks.Peek(job.ID)
			intent, intentRaw, _ := n.Maintenances.Load()
			_, control, _ := n.Roots.Load()
			taskRaw, _ := json.Marshal(observed)
			complete, err := ownership.MaintenanceReleaseCompleted(intentRaw, taskRaw)
			if cut == "control-present" {
				if observed.State != "interrupted" || control == nil || intent.Phase != "requested" || complete {
					t.Fatal("remaining control replayed or unprotected", observed, intent)
				}
			} else if cut == "terminal-failed" {
				if observed.State != "failed" || control != nil || intent.Phase != "requested" || complete {
					t.Fatal("terminal failure rewritten/unprotected", observed, intent)
				}
			} else if err != nil || !complete || observed.State != "succeeded" || control != nil || intent.Phase != "done" {
				t.Fatal("original completed effect not observed", observed, intent, err)
			}
			if runtime.initializations.Load() != 1 || runtime.maintenanceReboots.Load() != 1 {
				t.Fatal("observation formatted/rebooted")
			}
		})
	}
}

func stoppedReleaseFixture(t *testing.T) (Service, inventory.Snapshot, *maintenanceRuntimeFixture) {
	t.Helper()
	n, s, f, _ := maintenanceServiceFixture(t)
	view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "exit", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := n.ApplyMaintenance(context.Background(), view.Plan, "release-fixture-exit", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	waitStartTask(t, n, task.ID)
	waitMaintenanceReboot(t, f, 1)
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	s = maintenanceSnapshotPhase(s, "exited", false)
	s.Sources = append(s.Sources, inventory.Source{ID: "root-recovery", ReadState: inventory.Fresh})
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	if err = n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	return n, s, f
}

func TestReleasePreservesFilesystemOriginalOwnerHistoryAndNeverRequestsReboot(t *testing.T) {
	n, _, runtime := stoppedReleaseFixture(t)
	root, originalControl, _ := n.Roots.Load()
	_, originalRegistry, _ := n.Ownership.Load()
	originalEnable, _ := n.Tasks.Peek(root.TaskID)
	view, err := n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "release", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if view.Confirmation != "解除关联" || strings.Contains(view.Impact, "重启") {
		t.Fatal("release adopted reboot flow", view)
	}
	if _, raw, _ := n.Roots.Load(); string(raw) != string(originalControl) {
		t.Fatal("review changed control")
	}
	task, err := n.ApplyMaintenance(context.Background(), view.Plan, "release-original-key", view.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = waitStartTask(t, n, task.ID)
	if task.State != "succeeded" {
		t.Fatal(task.State, task.Error, task.Steps)
	}
	if current, raw, err := n.Roots.Load(); err != nil || current != nil || raw != nil {
		t.Fatal("control not removed", current, err)
	}
	if _, registry, _ := n.Ownership.Load(); string(registry) != string(originalRegistry) || runtime.initializations.Load() != 1 || runtime.maintenanceReboots.Load() != 1 {
		t.Fatal("release formatted initialized rebooted or altered registry")
	}
	afterEnable, _ := n.Tasks.Peek(root.TaskID)
	a, _ := json.Marshal(originalEnable)
	b, _ := json.Marshal(afterEnable)
	if string(a) != string(b) {
		t.Fatal("original enable history rebound")
	}
	intent, _, err := n.Maintenances.Load()
	if err != nil || intent.Phase != "done" || intent.Action != "release" || intent.ObservedBootID != intent.BeforeBootID {
		t.Fatal(intent, err)
	}
	if err = n.Maintenances.CheckNoPending(); err != nil {
		t.Fatal(err)
	}
	if again, err := n.ApplyMaintenance(context.Background(), view.Plan, "release-original-key", view.Confirmation, true, true); err != nil || again.ID != task.ID {
		t.Fatal("same key did not return original release", err)
	}
	for i := 0; i < 3; i++ {
		if err = n.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if status := n.Status(context.Background()); status.State != "off" || status.Association != nil || status.Maintenance == nil || status.Maintenance.TaskID != task.ID {
		t.Fatal("actual released base not projected", status)
	}
}

func TestReleaseRejectsRetainedOrUnregisteredSnapshotsAndStartupReferences(t *testing.T) {
	n, s, _ := stoppedReleaseFixture(t)
	root, _, _ := n.Roots.Load()
	s.Resources = append(s.Resources, inventory.Resource{ID: "lv:unregistered", Kind: "lv", Details: map[string]string{"vgUUID": root.Pool.VGUUID, "origin": root.Volume.Name}})
	if _, err := n.compileRelease(context.Background(), s, MaintenanceDraft{Action: "release", ResourceID: "lv:volume1"}); err == nil {
		t.Fatal("unregistered actual snapshot ignored")
	}
	for _, raw := range []string{"config mount\n option uuid '" + root.Volume.FSUUID + "'\n option enabled '0'\n", "config mount\n option target '/overlay'\n option enabled '1'\n", "config mount\n option device '/dev/dm-4'\n option enabled '1'\n", "config mount\n option label 'unbound'\n"} {
		if err := checkReleaseStartup([]byte(raw), *root); err == nil {
			t.Fatal("startup reference accepted", raw)
		}
	}
	if err := checkReleaseStartup([]byte("config mount\n option uuid '77777777-7777-4777-8777-777777777777'\n option target '/mnt/independent'\n option enabled '1'\n"), *root); err != nil {
		t.Fatal("independent UUID configuration was altered/rejected", err)
	}
	if _, err := os.Stat(n.Roots.Path); err != nil {
		t.Fatal("rejected review removed control", err)
	}
}

func TestReleaseStartupAllowsOnlyVerifiedBaseOverlay(t *testing.T) {
	n, _, _ := stoppedReleaseFixture(t)
	root, _, _ := n.Roots.Load()
	for _, sample := range []struct {
		uuid, device, target string
		allowed              bool
	}{
		{root.BaseUUID, "", "/overlay", true},
		{root.BaseUUID, "/dev/disk/by-uuid/" + root.BaseUUID, "/overlay", true},
		{"77777777-7777-4777-8777-777777777777", "", "/overlay", false},
		{root.Volume.FSUUID, "", "/overlay", false},
		{root.BaseUUID, "", "/ext_overlay", false},
		{root.BaseUUID, "/dev/" + root.Pool.VGName + "/" + root.Volume.Name, "/overlay", false},
	} {
		raw := "config mount\n option uuid '" + sample.uuid + "'\n option device '" + sample.device + "'\n option target '" + sample.target + "'\n option enabled '1'\n"
		if err := checkReleaseStartup([]byte(raw), *root); (err == nil) != sample.allowed {
			t.Fatalf("target %s uuid %s: %v", sample.target, sample.uuid, err)
		}
	}
}

func TestReleasePointHistoryRequiresExactTerminalOwnerAndActualDeletionOrCleanup(t *testing.T) {
	n, _, _ := stoppedReleaseFixture(t)
	root, _, _ := n.Roots.Load()
	c := ownership.RootPointClaim{ID: strings.Repeat("c", 32), SnapshotUUID: "snapshot-one", State: "deleted", DeletionState: "done", DeletionTaskID: strings.Repeat("d", 64)}
	for _, action := range []string{"delete", "restore", "cleanup"} {
		claim := c
		if action != "delete" {
			claim.State = "used"
		}
		p := map[string]any{"rootTaskId": root.TaskID, "rootSnapshotUuid": c.SnapshotUUID, "draft": map[string]string{"owner": "system", "action": action, "sourceId": root.Volume.ID, "pointId": c.ID}, "source": map[string]string{"owner": "system", "kind": "root_overlay", "id": root.Volume.ID, "resourceId": "lv:" + root.Volume.UUID}}
		response := map[string]any{"pointId": c.ID, "cleanupState": "done", "restoreState": "verified"}
		if action == "delete" {
			response = map[string]any{"point": map[string]string{"id": c.ID, "sourceId": root.Volume.ID, "owner": "system", "scope": "root_overlay", "state": "deleted"}}
		}
		params, _ := json.Marshal(p)
		result, _ := json.Marshal(response)
		task := execution.Task{ID: c.DeletionTaskID, State: "succeeded", Response: result, Plan: execution.Plan{Request: writeguard.Request{Action: "recovery-" + action, Targets: []writeguard.Target{{ID: "lv:" + root.Volume.UUID, Mode: "maintain"}}, Parameters: params}}}
		if !releasePointTaskKnown(task, *root, claim) {
			t.Fatal("completed exact point result rejected", action)
		}
		for _, mutation := range []string{"unfinished", "foreign-task", "foreign-root", "foreign-snapshot", "unknown-result", "wrong-mode", "wrong-point", "incomplete-cleanup"} {
			copy := task
			request := task.Plan.Request
			var parameters map[string]any
			json.Unmarshal(request.Parameters, &parameters)
			switch mutation {
			case "unfinished":
				copy.State = "interrupted"
			case "foreign-task":
				copy.ID = strings.Repeat("e", 64)
			case "foreign-root":
				parameters["rootTaskId"] = strings.Repeat("e", 64)
			case "foreign-snapshot":
				parameters["rootSnapshotUuid"] = "other-snapshot"
			case "unknown-result":
				copy.Response = nil
			case "wrong-mode":
				request.Targets = []writeguard.Target{{ID: "lv:" + root.Volume.UUID, Mode: "erase"}}
			case "wrong-point":
				parameters["draft"].(map[string]any)["pointId"] = strings.Repeat("e", 32)
			case "incomplete-cleanup":
				copy.Response = json.RawMessage(`{"pointId":"` + c.ID + `","cleanupState":"pending","restoreState":"verified"}`)
			}
			request.Parameters, _ = json.Marshal(parameters)
			copy.Plan.Request = request
			if releasePointTaskKnown(copy, *root, claim) {
				t.Fatal("unknown/foreign point history admitted", action, mutation)
			}
		}
	}
}
