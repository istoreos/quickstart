package sandboxapp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func succeededRootFixture(t *testing.T) (Service, inventory.Snapshot, *activationFixture, execution.Task) {
	t.Helper()
	n, s, f, task := awaitingFixture(t)
	boot := "44444444-4444-4444-8444-444444444444"
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = boot
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 253:3 / /ext_overlay rw - ext4 /dev/dm-3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
	s.Resources[3].Protected = true
	s.Resources[3].Details["majorMinor"] = "253:3"
	s.Resources[3].Details["systemVolumePurpose"] = "generic"
	s.Resources = append(s.Resources, inventory.Resource{ID: "fs:root", Kind: "filesystem", Protected: true, ReadState: inventory.Fresh, Filesystem: "ext4", Identity: inventory.Identity{UUID: "33333333-3333-4333-8333-333333333333", Reliable: true}, Parents: []string{"lv:volume1"}, Mounts: []string{"/ext_overlay"}, Details: map[string]string{"majorMinor": "253:3", "ext4GeometryState": "fresh"}})
	f.observation = sandboxboot.Observation{BootID: boot, LVUUID: "volume1", VGUUID: "vg1", FSUUID: "33333333-3333-4333-8333-333333333333", Root: inventory.RootOverlay{Upper: "/ext_overlay/upper", Work: "/ext_overlay/work", Lower: "/overlay/upper:/", MountPoint: "/ext_overlay", Filesystem: "ext4"}}
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	f.service = n
	if err := n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, err := n.Tasks.Peek(task.ID)
	if err != nil || task.State != "succeeded" {
		t.Fatal(task.State, err)
	}
	return n, s, f, task
}

func TestLaterBaseBootDoesNotRewriteSuccessfulEnableHistory(t *testing.T) {
	for _, mode := range []string{"new-base", "same-boot", "unknown-mounts", "stale-blocks", "different-base", "intent-exited"} {
		t.Run(mode, func(t *testing.T) {
			n, s, f, task := succeededRootFixture(t)
			taskPath := filepath.Join(filepath.Dir(n.Ownership.Path), "tasks", task.ID+".json")
			beforeTask, err := os.ReadFile(taskPath)
			if err != nil {
				t.Fatal(err)
			}
			root, raw, err := n.Roots.Load()
			if err != nil {
				t.Fatal(err)
			}
			n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
			boot := "55555555-5555-4555-8555-555555555555"
			if mode != "same-boot" {
				n.Files.(files)["/proc/sys/kernel/random/boot_id"] = boot
			}
			switch mode {
			case "unknown-mounts":
				delete(n.Files.(files), "/proc/self/mountinfo")
			case "stale-blocks":
				s.Sources[0].ReadState = inventory.Stale
			case "different-base":
				s.Resources[6].Identity.UUID = "99999999-9999-4999-8999-999999999999"
			case "intent-exited":
				root.Phase = "exited"
				raw, err = n.Roots.Save(*root, raw)
				if err != nil {
					t.Fatal(err)
				}
			}
			n.Reader = reader{s}
			n.Tasks = execution.New(n.Reader, filepath.Dir(taskPath))
			_ = n.Reconcile(context.Background())
			current, after, err := n.Roots.Load()
			if err != nil {
				t.Fatal(err)
			}
			afterTask, err := os.ReadFile(taskPath)
			if err != nil || !bytes.Equal(beforeTask, afterTask) {
				t.Fatal("historical task changed", err)
			}
			if f.initializations.Load() != 1 || f.reboots.Load() != 1 {
				t.Fatal("worker replayed work")
			}
			if mode == "new-base" {
				if current.Phase != "boot-failed" || current.ObservedBootID != boot || current.BeforeBootID != root.BeforeBootID || current.TaskID != task.ID || current.Volume != root.Volume {
					t.Fatalf("later actual base boot not recorded: %+v", current)
				}
				status := n.Status(context.Background())
				if status.State != "failed" || status.Association == nil || status.Association.TaskState != "succeeded" || status.Association.Reason == "" || len(status.Candidates) != 0 {
					t.Fatalf("current failure lost or historical success rewritten: %+v", status)
				}
				_ = n.Status(context.Background())
				if err = n.Reconcile(context.Background()); err != nil {
					t.Fatal(err)
				}
				_, again, _ := n.Roots.Load()
				if !bytes.Equal(after, again) {
					t.Fatal("same-boot polling rewrote failure")
				}
				// A subsequent base boot keeps the failure explicit, including
				// when a missing source has returned and is ready for resume.
				n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "66666666-6666-4666-8666-666666666666"
				if err = n.Reconcile(context.Background()); err != nil {
					t.Fatal(err)
				}
				status = n.Status(context.Background())
				if status.State != "failed" || status.Association.TaskState != "succeeded" {
					t.Fatal("subsequent base boot lost current failure", status)
				}
				afterTask, err = os.ReadFile(taskPath)
				if err != nil || !bytes.Equal(beforeTask, afterTask) {
					t.Fatal("subsequent base boot rewrote historical success", err)
				}
			} else if !bytes.Equal(raw, after) {
				t.Fatal("unknown, same-boot or intentional exit changed association")
			}
		})
	}
}

func TestLaterBaseBootConcurrentWorkersKeepHistory(t *testing.T) {
	n, _, f, task := succeededRootFixture(t)
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- n.Reconcile(context.Background()) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !strings.HasPrefix(err.Error(), "STORAGE_BUSY:") {
			t.Fatal(err)
		}
	}
	// The host lease may reject the overlapping worker. Its next tick must
	// observe the first result without writing a second transition.
	if err := n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	root, _, err := n.Roots.Load()
	if err != nil || root.Phase != "boot-failed" {
		t.Fatal(root, err)
	}
	old, err := n.Tasks.Peek(task.ID)
	if err != nil || old.State != "succeeded" || f.initializations.Load() != 1 || f.reboots.Load() != 1 {
		t.Fatal("concurrent workers replayed or changed history", err)
	}
}

type laterFirmwareFixture struct{ *activationFixture }

func (f laterFirmwareFixture) Check(context.Context, inventory.Resource, inventory.Resource) (string, error) {
	return strings.Repeat("b", 64), nil
}

func TestLaterBaseBootResumeRequiresOriginalFilesystemAndNewTask(t *testing.T) {
	for _, mode := range []string{"original-filesystem", "missing-filesystem", "different-filesystem", "protected-root-volume", "protected-root-filesystem", "other-consumer", "changed-firmware"} {
		t.Run(mode, func(t *testing.T) {
			n, s, provider, old := succeededRootFixture(t)
			n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
			n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
			if err := n.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			root, beforeRoot, err := n.Roots.Load()
			if err != nil {
				t.Fatal(err)
			}
			lv := &s.Resources[3]
			lv.Filesystem = "ext4"
			lv.Mounts = nil
			lv.Protected = mode == "protected-root-volume"
			lv.Details["rootSandboxClaim"] = root.Volume.ID
			lv.Details["rootSandboxTask"] = old.ID
			lv.Details["rootSandboxPhase"] = "boot-failed"
			lv.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
			fs := &s.Resources[len(s.Resources)-1]
			fs.Mounts = nil
			fs.Protected = mode == "protected-root-filesystem"
			fs.Details["rootSandboxClaim"] = root.Volume.ID
			fs.Details["rootSandboxTask"] = old.ID
			fs.Details["rootSandboxPhase"] = "boot-failed"
			fs.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
			if mode == "other-consumer" {
				fs.Consumers = append(fs.Consumers, inventory.Consumer{ID: "app:other"})
			}
			if mode == "missing-filesystem" {
				s.Resources = s.Resources[:len(s.Resources)-1]
				s.Resources[3].Filesystem = ""
			}
			if mode == "different-filesystem" {
				fs.Identity.UUID = "99999999-9999-4999-8999-999999999999"
			}
			n.Reader = reader{s}
			n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			if mode == "changed-firmware" {
				n.Preparation = laterFirmwareFixture{provider}
			}
			provider.service = n
			taskPath := filepath.Join(filepath.Dir(n.Ownership.Path), "tasks", old.ID+".json")
			beforeTask, err := os.ReadFile(taskPath)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := n.Preflight(context.Background(), Draft{Kind: "resume", ResourceID: "lv:volume1"}, true)
			if mode != "original-filesystem" {
				if err == nil {
					t.Fatal("missing or changed original filesystem allowed resume")
				}
				_, after, _ := n.Roots.Load()
				afterTask, readErr := os.ReadFile(taskPath)
				if readErr != nil || !bytes.Equal(beforeRoot, after) || !bytes.Equal(beforeTask, afterTask) {
					t.Fatal("rejected preflight changed durable state", readErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var p Parameters
			if err = json.Unmarshal(preview.Plan.Request.Parameters, &p); err != nil {
				t.Fatal(err)
			}
			if p.AllowFormat || p.PreviousTaskID != old.ID || p.Volume != root.Volume {
				t.Fatal("resume lost original nonformatting intent", p)
			}
			_, afterRoot, _ := n.Roots.Load()
			if !bytes.Equal(beforeRoot, afterRoot) {
				t.Fatal("preflight changed root association")
			}
			next, err := n.Apply(context.Background(), preview.Plan, "later-boot-original-volume", Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			next = waitStartTask(t, n, next.ID)
			if next.ID == old.ID || next.State != execution.AwaitingReboot {
				t.Fatal(next.State, next.Error)
			}
			for deadline := time.Now().Add(time.Second); provider.reboots.Load() != 2 && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}
			again, err := n.Apply(context.Background(), preview.Plan, "later-boot-original-volume", Confirmation, true, true)
			if err != nil || again.ID != next.ID || provider.initializations.Load() != 2 || provider.reboots.Load() != 2 {
				t.Fatal("same key replayed re-enable", err)
			}
			afterTask, err := os.ReadFile(taskPath)
			if err != nil || !bytes.Equal(beforeTask, afterTask) {
				t.Fatal("resume changed historical success", err)
			}
			current, _, err := n.Roots.Load()
			if err != nil || current.TaskID != next.ID || current.Volume != root.Volume || current.Phase != "boot-requested" {
				t.Fatal(current, err)
			}
		})
	}
}
