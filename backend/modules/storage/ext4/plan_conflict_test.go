package ext4

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestSamePlanDestinationConflictsAreRejectedBeforeAnyWrites(t *testing.T) {
	for _, paths := range [][2]string{{"/mnt/storage-plan-a", "/mnt/storage-plan-a"}, {"/mnt/storage-plan-a", "/mnt/storage-plan-a/nested"}, {"/mnt/storage-plan-a/nested", "/mnt/storage-plan-a"}} {
		r, p := fixture()
		second := r.s.Resources[0]
		second.ID = "disk-two"
		second.Name = "second-disk"
		second.CurrentPath = "/dev/testsecond"
		second.Identity.Key = "serial:two"
		r.s.Resources = append(r.s.Resources, second)
		service := New(r, execution.New(r, t.TempDir()), p)
		_, err := service.Preflight(context.Background(), []Draft{{Kind: "prepare-ext4-disk", ResourceID: "disk", MountPoint: paths[0]}, {Kind: "prepare-ext4-disk", ResourceID: "disk-two", MountPoint: paths[1]}}, true)
		if err == nil || !strings.Contains(err.Error(), "PLAN_MOUNT_CONFLICT") {
			t.Fatalf("known impossible plan admitted before destructive writes: %v (%v)", paths, err)
		}
		if len(p.calls) != 0 {
			t.Fatal("preflight performed writes", p.calls)
		}
	}
}

func TestLabelBoundFilesystemCannotBeReformattedOrDuplicatedByNewMount(t *testing.T) {
	for _, kind := range []string{"mount-existing-ext4", "format-ext4"} {
		r, p := mountedFixture()
		r.s.Resources[1].Details["partitionNumber"] = "1"
		p.parts[1] = Bounds{2048, 200000}
		r.s.Resources[1].Consumers = []inventory.Consumer{{ID: "fstab-label:legacy", Purpose: "use unique UUID in system mount settings"}}
		service := New(r, execution.New(r, t.TempDir()), p)
		_, err := service.Preflight(context.Background(), []Draft{{Kind: kind, ResourceID: "part", MountPoint: "/mnt/new"}}, true)
		if err == nil || !strings.Contains(err.Error(), "FSTAB_LABEL_REFERENCE") {
			t.Fatal(kind, err)
		}
	}
}
