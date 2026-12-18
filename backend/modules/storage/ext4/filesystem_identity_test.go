package ext4

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func noSerialFixture() (*fakeReader, *fakeProvider) {
	r, p := mountedFixture()
	for i := range r.s.Resources {
		r.s.Resources[i].Identity.Reliable = false
		r.s.Resources[i].Identity.Reason = "IDENTITY_UNRELIABLE"
	}
	r.s.Resources[0].Details["diskSequence"] = "17"
	r.s.Resources[0].Details["bootID"] = "test-boot"
	r.s.Resources[1].Details["majorMinor"] = "7:1"
	return r, p
}
func TestNoSerialExistingEXT4MountAndUnmountKeepFiles(t *testing.T) {
	r, p := noSerialFixture()
	tasks := execution.New(r, t.TempDir())
	service := New(r, tasks, p)
	for i, kind := range []string{"mount-existing-ext4", "unmount"} {
		preview, err := service.Preflight(context.Background(), []Draft{{Kind: kind, ResourceID: "part", MountPoint: "/mnt/existing"}}, true)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		task, err := service.Apply(context.Background(), preview.Plan, "uuid-only-operation-"+string(rune('a'+i)), "", true, true)
		if err != nil {
			t.Fatal(err)
		}
		if result := done(t, tasks, task.ID); result.State != "succeeded" {
			t.Fatal(result)
		}
	}
	if p.fileData != "retained sentinel" || strings.Contains(strings.Join(p.calls, " "), "mkfs") || strings.Contains(strings.Join(p.calls, " "), "parted") {
		t.Fatal(p.calls, p.fileData)
	}
}
func TestNoSerialUUIDPlansRejectChangedSourceAndKeepEraseDenied(t *testing.T) {
	for _, change := range []string{"sequence", "boot", "uuid", "duplicate", "mount", "app", "protected"} {
		t.Run(change, func(t *testing.T) {
			r, p := noSerialFixture()
			tasks := execution.New(r, t.TempDir())
			s := New(r, tasks, p)
			preview, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/existing"}}, true)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "sequence":
				r.s.Resources[0].Details["diskSequence"] = "18"
			case "boot":
				r.s.Resources[0].Details["bootID"] = "another-boot"
			case "uuid":
				r.s.Resources[2].Identity.UUID = "other-uuid"
			case "duplicate":
				f := r.s.Resources[2]
				f.ID = "clone"
				f.CurrentPath = "/dev/clone"
				f.Parents = []string{"clone-block"}
				r.s.Resources = append(r.s.Resources, f)
			case "mount":
				r.s.Resources[2].Mounts = []string{"/mnt/replaced"}
			case "app":
				r.s.Resources[1].Consumers = append(r.s.Resources[1].Consumers, inventory.Consumer{ID: "holder:foreign", Purpose: "new holder"})
			case "protected":
				r.s.Resources[1].Protected = true
			}
			if _, err = s.Apply(context.Background(), preview.Plan, "changed-identity-key", "", true, true); err == nil {
				t.Fatal("changed source accepted")
			}
			if len(p.calls) > 0 {
				t.Fatal(p.calls)
			}
		})
	}
	r, p := noSerialFixture()
	s := New(r, execution.New(r, t.TempDir()), p)
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "format-ext4", ResourceID: "part", MountPoint: "/mnt/existing"}}, true); err == nil {
		t.Fatal("formatting allowed without physical identity")
	}
}

func TestNoSerialExistingFilesystemCanRequestRecommendedMount(t *testing.T) {
	r, p := noSerialFixture()
	s := New(r, execution.New(r, t.TempDir()), p)
	s.SetMountNamer(func(_ context.Context, path string) (string, error) {
		if path != "/dev/sdb1" {
			t.Fatal(path)
		}
		return "/mnt/connection-1", nil
	})
	if path, err := s.RecommendedMount(context.Background(), "part"); err != nil || path != "/mnt/connection-1" {
		t.Fatal(path, err)
	}
	r.s.Resources[0].Details["diskSequence"] = ""
	if _, err := s.RecommendedMount(context.Background(), "part"); err == nil {
		t.Fatal("unknown filesystem instance named")
	}
}
