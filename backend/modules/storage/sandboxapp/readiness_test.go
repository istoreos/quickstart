package sandboxapp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestMissingResumeVolumeDoesNotClaimFirmwareIsUnverified(t *testing.T) {
	n, s, f, task := succeededRootFixture(t)
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
	n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
	resources := make([]inventory.Resource, 0, len(s.Resources))
	for _, r := range s.Resources {
		if r.ID != "lv:volume1" && r.ID != "fs:root" {
			resources = append(resources, r)
		}
	}
	s.Resources = resources
	n.Reader = reader{s}
	n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
	if err := n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	status := n.Status(context.Background())
	if status.State != "failed" || status.Association == nil || status.Association.TaskID != task.ID || status.ResumeReason == "" || strings.Contains(status.ResumeReason, "固件") {
		t.Fatalf("missing source must not invent a firmware failure: %+v", status)
	}
	if f.initializations.Load() != 1 || f.reboots.Load() != 1 {
		t.Fatal("status replayed initialization or reboot")
	}
}

// The same fake prerequisite check is deliberately separate from initialization.
func (f *preparationFixture) CheckSnapshot(ctx context.Context, _ inventory.Snapshot, source, base inventory.Resource) (string, error) {
	return f.Check(ctx, source, base)
}

func TestReadinessPublishesOnlyTrustedRawVolumesWithoutPreparingThem(t *testing.T) {
	for _, mode := range []string{"ready", "no-activation", "boot-unavailable", "already-formatted", "filesystem-child", "incus", "missing-volume", "stale-source", "protected-source", "ordinary-root"} {
		t.Run(mode, func(t *testing.T) {
			n, s, prep := startFixture(t)
			activation := &activationFixture{service: n}
			n.Preparation = activation
			switch mode {
			case "no-activation":
				n.Preparation = prep
			case "boot-unavailable":
				activation.err = errors.New("SANDBOX_BOOT_DRIVER_UNPROVEN: 此来源的启动驱动尚未核实")
			case "already-formatted":
				s.Resources[3].Filesystem = "ext4"
			case "filesystem-child":
				s.Resources = append(s.Resources, inventory.Resource{ID: "fs:existing", Kind: "filesystem", Parents: []string{"lv:volume1"}})
			case "incus":
				s.Resources[3].Owner = "incus"
			case "missing-volume":
				s.Resources = append(s.Resources[:3], s.Resources[4:]...)
			case "stale-source":
				s.Sources[0].ReadState = inventory.Stale
			case "protected-source":
				s.Resources[0].Protected = true
			case "ordinary-root":
				n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /ext_overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
				s.Resources[6].Mounts = []string{"/ext_overlay"}
			}
			n.Reader = reader{s}
			state := n.Status(context.Background())
			ready := len(state.Candidates) == 1 && state.Candidates[0].Reason == "" && state.EnableReason == ""
			if ready != (mode == "ready") {
				t.Fatalf("readiness mismatch: %+v", state)
			}
			if (mode == "already-formatted" || mode == "filesystem-child" || mode == "incus" || mode == "missing-volume") && len(state.Candidates) != 0 {
				t.Fatal("non-raw, foreign or absent resource leaked into selection", state.Candidates)
			}
			if activation.initializations.Load() != 0 || activation.reboots.Load() != 0 {
				t.Fatal("readiness prepared or rebooted")
			}
			if _, err := os.Stat(filepath.Dir(n.Roots.Path)); !os.IsNotExist(err) {
				t.Fatal("GET created control", err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(n.Ownership.Path), "tasks")); !os.IsNotExist(err) {
				t.Fatal("GET created task state", err)
			}
		})
	}
}
