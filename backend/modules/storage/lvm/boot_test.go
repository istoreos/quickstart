package lvm

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (f *fixture) RestoreVolumeMount(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string) error {
	if f.fail == "boot-config" {
		return errors.New("FSTAB_CONFLICT")
	}
	return f.mutate(ctx, "restore-existing-mount", func() {
		for i := range f.s.Resources {
			if f.s.Resources[i].ID == lv.ID || f.s.Resources[i].ID == b.FilesystemID {
				f.s.Resources[i].Mounts = []string{path}
			}
		}
	})
}

func TestGenericBootRestoresOnlyOptedInCompleteOwnedVolume(t *testing.T) {
	for _, scenario := range []string{"ready", "app-consumer", "opt-out", "partial", "raw", "protected", "foreign", "changed-uuid", "changed-source", "changed-config", "busy"} {
		t.Run(scenario, func(t *testing.T) {
			s, f, store, tasks, pool := ownedFixture(t)
			s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
			f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "mount", State: "ready"}, inventory.Capability{Feature: "ext4-mount", State: "ready"}, inventory.Capability{Feature: "persistent-mount", State: "ready"})
			runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864"}, "boot-create")
			registry, raw, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			for i := range f.s.Resources {
				r := &f.s.Resources[i]
				if scenario == "app-consumer" && (r.ID == "lv:volume1" || r.Kind == "filesystem") {
					r.Consumers = append(r.Consumers, inventory.Consumer{ID: "app:lighthost:" + registry.Volumes[0].MountPoint + "/lighthost"})
				}
				if r.ID == "lv:volume1" || r.Kind == "filesystem" {
					r.Mounts = []string{}
					r.Details["mountRecords"] = ""
				}
				if r.ID == "lv:volume1" && scenario == "protected" {
					r.Protected = true
				}
				if r.ID == "lv:volume1" && scenario == "foreign" {
					r.Owner = "incus"
				}
				if r.Kind == "filesystem" && scenario == "changed-uuid" {
					r.Identity.UUID = "different"
				}
			}
			switch scenario {
			case "opt-out":
				registry.Volumes[0].AutoMount = false
			case "partial":
				registry.Volumes[0].State = "preparing"
			case "raw":
				registry.Volumes[0].Initialization = "raw"
				registry.Volumes[0].AutoMount = false
				registry.Volumes[0].MountPoint = ""
			case "changed-source":
				registry.Pools[0].Source.Key = "serial:other-disk"
			case "changed-config":
				f.fail = "boot-config"
			}
			if err := store.Save(registry, raw); err != nil {
				t.Fatal(err)
			}
			_, before, _ := store.Load()
			oldTasks, _ := tasks.List()
			f.calls = nil
			if scenario == "busy" {
				err = tasks.WithHostLease(context.Background(), func(context.Context) error { return s.RestoreAutoMounts(context.Background()) })
			} else {
				err = s.RestoreAutoMounts(context.Background())
			}
			shouldSkip := scenario == "opt-out" || scenario == "partial" || scenario == "raw"
			if (err == nil) != (scenario == "ready" || scenario == "app-consumer" || shouldSkip) {
				t.Fatalf("unexpected result: %v", err)
			}
			if scenario == "ready" || scenario == "app-consumer" {
				if !reflect.DeepEqual(f.calls, []string{"restore-existing-mount"}) {
					t.Fatal("boot did something other than restore", f.calls)
				}
			} else if len(f.calls) != 0 {
				t.Fatal("unqualified boot mutated storage", f.calls)
			}
			_, after, _ := store.Load()
			newTasks, _ := tasks.List()
			if string(before) != string(after) || !reflect.DeepEqual(oldTasks, newTasks) {
				t.Fatal("boot rewrote registration or tasks")
			}
		})
	}
}

func TestGenericBootReportsMissingRegistryWithoutStorageWrites(t *testing.T) {
	s, f, store, _, _ := ownedFixture(t)
	if err := os.Remove(store.Path); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	err := s.RestoreAutoMounts(context.Background())
	if err == nil || !strings.Contains(err.Error(), "LVM_BOOT_REGISTRY_MISSING") || len(f.calls) != 0 {
		t.Fatalf("missing registration was silently accepted or wrote storage: %v %v", err, f.calls)
	}
	for _, path := range []string{ownership.Path, hotplug.SystemVGListPath, hotplug.HostAppVGListPath} {
		if !strings.Contains(volumeKeepEntries, path+"\n") {
			t.Fatalf("upgrade keep list omits %s", path)
		}
	}
}
