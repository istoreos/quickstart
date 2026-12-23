package ext4

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestExistingDataFilesystemMountAndUnmountPreserveFiles(t *testing.T) {
	for _, sample := range []struct{ filesystem, uuid string }{
		{"btrfs", "12dc814b-b9b0-4cab-898a-4fd8b15866ce"},
		{"exfat", "ABCD-1234"},
		{"ntfs", "1234567890ABCDEF"},
	} {
		t.Run(sample.filesystem, func(t *testing.T) {
			r, p := mountedFixture()
			r.s.Resources[1].Filesystem = sample.filesystem
			r.s.Resources[2].Filesystem = sample.filesystem
			r.s.Resources[2].Identity.UUID = sample.uuid
			r.s.Capabilities = append(r.s.Capabilities, inventory.Capability{Feature: "mount:" + sample.filesystem, State: "ready"})
			tasks := execution.New(r, t.TempDir())
			s := New(r, tasks, p)
			preview, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-filesystem", ResourceID: "part", MountPoint: "/mnt/files"}}, true)
			if err != nil || preview.Plan.Request.Action != "ordinary-filesystem" || len(p.calls) != 0 {
				t.Fatal(err, preview, p.calls)
			}
			task, err := s.Apply(context.Background(), preview.Plan, "mount-"+sample.filesystem, "", true, true)
			if err != nil || done(t, tasks, task.ID).State != "succeeded" {
				t.Fatal(err, p.calls)
			}
			if p.configuredFilesystem != sample.filesystem || r.s.Resources[2].Identity.UUID != sample.uuid || p.fileData != "retained sentinel" || strings.Contains(strings.Join(p.calls, "|"), "mkfs") || strings.Contains(strings.Join(p.calls, "|"), "parted") {
				t.Fatal("mount changed files or identity", p.calls)
			}
			preview, err = s.Preflight(context.Background(), []Draft{{Kind: "unmount-filesystem", ResourceID: "part"}}, true)
			if err != nil {
				t.Fatal(err)
			}
			task, err = s.Apply(context.Background(), preview.Plan, "unmount-"+sample.filesystem, "", true, true)
			if err != nil || done(t, tasks, task.ID).State != "succeeded" || len(r.s.Resources[2].Mounts) != 0 || p.fileData != "retained sentinel" {
				t.Fatal("unmount failed or changed files", err, p.calls)
			}
		})
	}
}

func TestDataFilesystemMountCapabilityAndIdentityAreIndependent(t *testing.T) {
	r, p := mountedFixture()
	r.s.Resources[1].Filesystem = "ntfs"
	r.s.Resources[2].Filesystem = "ntfs"
	r.s.Resources[2].Identity.UUID = "1234567890ABCDEF"
	r.s.Resources[1].Mounts = []string{"/mnt/files"}
	r.s.Resources[2].Mounts = []string{"/mnt/files"}
	tasks := execution.New(r, t.TempDir())
	s := New(r, tasks, p)
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-filesystem", ResourceID: "part", MountPoint: "/mnt/files"}}, true); err == nil {
		t.Fatal("mount without kernel capability accepted")
	}
	preview, err := s.Preflight(context.Background(), []Draft{{Kind: "unmount-filesystem", ResourceID: "part"}}, true)
	if err != nil {
		t.Fatal("missing mount capability blocked safe unmount", err)
	}
	r.s.Resources[2].Identity.UUID = "0000000000000000"
	if _, err := s.Apply(context.Background(), preview.Plan, "changed-data-uuid", "", true, true); err == nil || len(p.calls) != 0 {
		t.Fatal("changed filesystem reached unmount", err, p.calls)
	}
}
