package sandboxapp

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func awaitingFixture(t *testing.T) (Service, inventory.Snapshot, *activationFixture, execution.Task) {
	t.Helper()
	n, s, _ := startFixture(t)
	f := &activationFixture{service: n}
	n.Preparation = f
	f.service = n
	preview, err := n.Preflight(context.Background(), Draft{Kind: "enable", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := n.Apply(context.Background(), preview.Plan, "root-reconcile-owner", Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = waitStartTask(t, n, task.ID)
	for deadline := time.Now().Add(time.Second); f.reboots.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if task.State != execution.AwaitingReboot || f.reboots.Load() != 1 {
		t.Fatal(task.State)
	}
	return n, s, f, task
}
func TestRebootReconciliationRequiresNewBootAndActualOwnerOutcome(t *testing.T) {
	for _, mode := range []string{"same-boot", "new-base-failed", "active-verified", "unknown-observation", "wrong-lv", "old-observed-boot"} {
		t.Run(mode, func(t *testing.T) {
			n, s, f, task := awaitingFixture(t)
			files := n.Files.(files)
			newBoot := "44444444-4444-4444-8444-444444444444"
			if mode != "same-boot" {
				files["/proc/sys/kernel/random/boot_id"] = newBoot
			}
			if mode != "same-boot" && mode != "new-base-failed" {
				files["/proc/self/mountinfo"] = "1 0 253:3 / /ext_overlay rw - ext4 /dev/dm-3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
				s.Resources[3].Protected = true
				s.Resources[3].Details["majorMinor"] = "253:3"
				s.Resources[3].Details["systemVolumePurpose"] = "generic"
				s.Resources = append(s.Resources, inventory.Resource{ID: "fs:root", Kind: "filesystem", Protected: true, ReadState: inventory.Fresh, Filesystem: "ext4", Identity: inventory.Identity{UUID: "33333333-3333-4333-8333-333333333333", Reliable: true}, Parents: []string{"lv:volume1"}, Mounts: []string{"/ext_overlay"}, Details: map[string]string{"majorMinor": "253:3", "ext4GeometryState": "fresh"}})
				f.observation = sandboxboot.Observation{BootID: newBoot, LVUUID: "volume1", VGUUID: "vg1", FSUUID: "33333333-3333-4333-8333-333333333333", Root: inventory.RootOverlay{Upper: "/ext_overlay/upper", Work: "/ext_overlay/work", Lower: "/overlay/upper:/", MountPoint: "/ext_overlay", Filesystem: "ext4"}}
				if mode == "unknown-observation" {
					f.observationError = errors.New("FACTS_UNAVAILABLE")
				}
				if mode == "wrong-lv" {
					f.observation.LVUUID = "other"
				}
				if mode == "old-observed-boot" {
					f.observation.BootID = "11111111-1111-4111-8111-111111111111"
				}
			}
			n.Reader = reader{s}
			n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			f.service = n
			err := n.Reconcile(context.Background())
			result, readErr := n.Tasks.Peek(task.ID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			root, _, readErr := n.Roots.Load()
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch mode {
			case "same-boot":
				if err != nil || result.State != execution.AwaitingReboot || root.Phase != "boot-requested" {
					t.Fatal(result.State, root.Phase, err)
				}
			case "new-base-failed":
				if err != nil || result.State != "failed" || root.Phase != "boot-failed" {
					t.Fatal(result.State, root.Phase, err)
				}
			case "active-verified":
				if err != nil || result.State != "succeeded" || root.Phase != "active" || root.ObservedBootID != newBoot {
					t.Fatal(result.State, root.Phase, err)
				}
				status := n.Status(context.Background())
				if status.State != "running" || status.Association == nil || status.Association.TaskID != task.ID {
					t.Fatal("verified task missing from status", status)
				}
				if status.PointReason != "" || status.MaintenanceReason == "" {
					t.Fatal("root point owner API or closed maintenance boundary lost", status)
				}
			default:
				if err == nil || result.State != execution.AwaitingReboot || root.Phase != "boot-requested" {
					t.Fatal(result.State, root.Phase, err)
				}
			}
		})
	}
}
