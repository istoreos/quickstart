package lvm

import (
	"context"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"strings"
	"testing"
)

func (f *fixture) CheckVolumeMount(context.Context, ext4.MountIntent) error { return nil }
func (f *fixture) MountVolume(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string, auto bool) error {
	err := f.mutate(ctx, "mount-volume", func() {
		for i := range f.s.Resources {
			r := &f.s.Resources[i]
			if r.ID == lv.ID || r.ID == b.FilesystemID {
				r.Mounts = []string{path}
				r.Details["mountRecords"] = "verified-mounted"
			}
		}
	})
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "persist-volume")
	if f.fail == "persist-volume" {
		return errors.New("injected fstab persistence failure after mount")
	}
	return nil
}
func (f *fixture) UnmountVolume(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, _ string) error {
	return f.mutate(ctx, "unmount-volume", func() {
		for i := range f.s.Resources {
			r := &f.s.Resources[i]
			if r.ID == lv.ID || r.ID == b.FilesystemID {
				r.Mounts = []string{}
				r.Details["mountRecords"] = ""
			}
		}
	})
}
func (f *fixture) ReleaseVolumeMount(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string) error {
	return f.mutate(ctx, "release-volume-mount", func() {
		for i := range f.s.Resources {
			r := &f.s.Resources[i]
			if r.ID == lv.ID || r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
				delete(r.Details, "configuredMount")
				delete(r.Details, "automaticMount")
				delete(r.Details, "fstabSection")
			}
		}
	})
}

func TestGenericVolumeInitializationPathsAndRawVolumeContinuation(t *testing.T) {
	for _, init := range []string{"raw", "format", "mount"} {
		t.Run(init, func(t *testing.T) {
			s, f, store, tasks, pool := ownedFixture(t)
			f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "mount", State: "ready"}, inventory.Capability{Feature: "ext4-mount", State: "ready"}, inventory.Capability{Feature: "persistent-mount", State: "ready"})
			nameCalls := 0
			s.SetInitialAlias(func(_ context.Context, id, key, name string) error {
				nameCalls++
				if id != "lv:volume1" || key != "lv:volume1" || name != "照片归档" {
					t.Fatal(id, key, name)
				}
				return nil
			})
			task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864", Name: "照片归档", Initialization: init}, "generic-create-"+init)
			if task.State != "succeeded" {
				t.Fatalf("%+v", task)
			}
			r, _, err := store.Load()
			if err != nil || len(r.Volumes) != 1 || r.Volumes[0].Purpose != "generic" || r.Volumes[0].State != "ready" || r.Volumes[0].InitialAlias != "" || nameCalls != 1 {
				t.Fatal(r, err, nameCalls)
			}
			v := r.Volumes[0]
			snap := f.Snapshot(context.Background(), true)
			lv, _ := snap.Resource("lv:volume1")
			fs, exists := volumeFS(snap, lv)
			if (init != "raw") != exists {
				t.Fatal("incorrect formatting result", init, exists)
			}
			if init == "mount" && (len(fs.Mounts) != 1 || fs.Mounts[0] != "/mnt/volume-"+v.ID) {
				t.Fatal(fs.Mounts, v)
			}
			if init == "format" && len(fs.Mounts) != 0 {
				t.Fatal(fs.Mounts)
			}
			if init == "raw" {
				task = runVolume(t, s, tasks, Draft{Kind: "initialize-system-volume", ResourceID: lv.ID, Initialization: "format"}, "generic-initialize-raw")
				if task.State != "succeeded" {
					t.Fatalf("%+v", task)
				}
				snap = f.Snapshot(context.Background(), true)
				fs, exists = volumeFS(snap, lv)
				if !exists || fs.Identity.UUID != v.FSUUID {
					t.Fatal(fs)
				}
			}
		})
	}
}

func TestGenericMountPersistenceFailureResumesWithoutCreateOrFormat(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "mount", State: "ready"}, inventory.Capability{Feature: "ext4-mount", State: "ready"}, inventory.Capability{Feature: "persistent-mount", State: "ready"})
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	f.fail = "persist-volume"
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864", Name: "通用卷"}, "generic-fstab-failure")
	if task.State != "failed" {
		t.Fatal(task)
	}
	r, _, err := store.Load()
	if err != nil || r.Volumes[0].State != "preparing" {
		t.Fatal(r, err)
	}
	uuid := r.Volumes[0].FSUUID
	f.fail = ""
	task = runVolume(t, s, tasks, Draft{Kind: "finish-system-volume", ResourceID: "lv:volume1"}, "generic-fstab-finish")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	counts := map[string]int{}
	for _, call := range f.calls {
		counts[call]++
	}
	if counts["create-volume"] != 1 || counts["format-volume"] != 1 || counts["persist-volume"] != 2 {
		t.Fatal(counts)
	}
	r, _, err = store.Load()
	if err != nil || r.Volumes[0].State != "ready" || r.Volumes[0].FSUUID != uuid {
		t.Fatal(r, err)
	}
	task = runVolume(t, s, tasks, Draft{Kind: "unmount-system-volume", ResourceID: "lv:volume1"}, "generic-unmount")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	task = runVolume(t, s, tasks, Draft{Kind: "mount-system-volume", ResourceID: "lv:volume1", MountPoint: "/mnt/manual-volume"}, "generic-remount")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	counts = map[string]int{}
	for _, call := range f.calls {
		counts[call]++
	}
	if counts["format-volume"] != 1 || counts["create-volume"] != 1 {
		t.Fatal(counts)
	}
}

func TestGenericVolumeMustReleaseExactOfflineMountPolicyBeforeDelete(t *testing.T) {
	s, f, _, tasks, pool := ownedFixture(t)
	f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "mount", State: "ready"}, inventory.Capability{Feature: "ext4-mount", State: "ready"}, inventory.Capability{Feature: "persistent-mount", State: "ready"})
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	created := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864", Name: "退出测试卷"}, "release-create")
	if created.State != "succeeded" {
		t.Fatal(created)
	}
	registry, _, err := s.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	path := registry.Volumes[0].MountPoint
	f.mu.Lock()
	for i := range f.s.Resources {
		r := &f.s.Resources[i]
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:volume1" {
			r.Details["configuredMount"] = path
			r.Details["automaticMount"] = "true"
			r.Details["fstabSection"] = "quickstart_storage_test"
		}
	}
	f.mu.Unlock()
	if _, err = s.Preflight(context.Background(), []Draft{{Kind: "release-system-volume-mount", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("mounted volume policy released")
	}
	unmounted := runVolume(t, s, tasks, Draft{Kind: "unmount-system-volume", ResourceID: "lv:volume1"}, "release-unmount")
	if unmounted.State != "succeeded" {
		t.Fatal(unmounted)
	}
	if _, err = s.Preflight(context.Background(), []Draft{{Kind: "delete-system-volume", ResourceID: "lv:volume1"}}, true); err == nil || !strings.Contains(err.Error(), "LVM_PERSISTENT_MOUNT") {
		t.Fatal("delete skipped retained policy", err)
	}
	for _, change := range []struct {
		name    string
		apply   func(*inventory.Snapshot)
		restore func(*inventory.Snapshot)
	}{
		{"ambiguous", func(s *inventory.Snapshot) {
			for i := range s.Resources {
				if s.Resources[i].Kind == "filesystem" && len(s.Resources[i].Parents) == 1 && s.Resources[i].Parents[0] == "lv:volume1" {
					s.Resources[i].Details["fstabState"] = "ambiguous"
				}
			}
		}, func(s *inventory.Snapshot) {
			for i := range s.Resources {
				delete(s.Resources[i].Details, "fstabState")
			}
		}},
		{"anonymous policy", func(s *inventory.Snapshot) {
			for i := range s.Resources {
				if s.Resources[i].Kind == "filesystem" && len(s.Resources[i].Parents) == 1 && s.Resources[i].Parents[0] == "lv:volume1" {
					s.Resources[i].Details["fstabSection"] = "@mount[0]"
				}
			}
		}, func(s *inventory.Snapshot) {
			for i := range s.Resources {
				if s.Resources[i].Kind == "filesystem" && len(s.Resources[i].Parents) == 1 && s.Resources[i].Parents[0] == "lv:volume1" {
					s.Resources[i].Details["fstabSection"] = "quickstart_storage_test"
				}
			}
		}},
		{"application", func(s *inventory.Snapshot) {
			for i := range s.Resources {
				if s.Resources[i].ID == "lv:volume1" {
					s.Resources[i].Consumers = append(s.Resources[i].Consumers, inventory.Consumer{ID: "app:test:volume"})
				}
			}
		}, func(s *inventory.Snapshot) {
			for i := range s.Resources {
				if s.Resources[i].ID == "lv:volume1" {
					s.Resources[i].Consumers = nil
				}
			}
		}},
		{"stale applications", func(s *inventory.Snapshot) {
			for i := range s.Sources {
				if s.Sources[i].ID == "applications" {
					s.Sources[i].ReadState = inventory.Stale
				}
			}
		}, func(s *inventory.Snapshot) {
			for i := range s.Sources {
				if s.Sources[i].ID == "applications" {
					s.Sources[i].ReadState = inventory.Fresh
				}
			}
		}},
	} {
		t.Run(change.name, func(t *testing.T) {
			f.mu.Lock()
			change.apply(&f.s)
			f.mu.Unlock()
			if _, err := s.Preflight(context.Background(), []Draft{{Kind: "release-system-volume-mount", ResourceID: "lv:volume1"}}, true); err == nil {
				t.Fatal("unsafe release accepted")
			}
			f.mu.Lock()
			change.restore(&f.s)
			f.mu.Unlock()
		})
	}
	released := runVolume(t, s, tasks, Draft{Kind: "release-system-volume-mount", ResourceID: "lv:volume1"}, "release-policy")
	if released.State != "succeeded" {
		t.Fatal(released)
	}
	snapshot := f.Snapshot(context.Background(), true)
	lv, ok := snapshot.Resource("lv:volume1")
	if !ok {
		t.Fatal("volume missing after release")
	}
	fs, _ := volumeFS(snapshot, lv)
	if fs.Details["configuredMount"] != "" || len(fs.Mounts) != 0 {
		t.Fatal(fs)
	}
	deleted := runVolume(t, s, tasks, Draft{Kind: "delete-system-volume", ResourceID: "lv:volume1"}, "release-delete")
	if deleted.State != "succeeded" {
		t.Fatal(deleted)
	}
}

func TestRawCreationDoesNotRequireFormattingOrMountCapabilities(t *testing.T) {
	s, f, _, _, pool := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	f.mu.Lock()
	caps := []inventory.Capability{}
	for _, cap := range f.s.Capabilities {
		if cap.Feature != "ext4" {
			caps = append(caps, cap)
		}
	}
	f.s.Capabilities = caps
	f.mu.Unlock()
	d := Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864", Name: "空白卷", Initialization: "raw"}
	p, err := s.Preflight(context.Background(), []Draft{d}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.Name = ""
	optional, err := s.Preflight(context.Background(), []Draft{d}, true)
	if err != nil || optional.Volume == nil || optional.Volume.Name != "存储卷" || optional.Confirmation != "" {
		t.Fatal(optional, err)
	}
	if len(f.calls) != 0 {
		t.Fatal("preflight wrote a volume", f.calls)
	}
	for _, cap := range p.Plan.Request.Capabilities {
		if cap == "ext4" || cap == "mount" || cap == "persistent-mount" {
			t.Fatal(p.Plan.Request.Capabilities)
		}
	}
	d.Initialization = "format"
	if _, err = s.Preflight(context.Background(), []Draft{d}, true); err == nil {
		t.Fatal("missing format capability was ignored")
	}
}

func TestPoolReportsAllocatableCapacityAndIndependentInitializationCapabilities(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Name: "预算卷", Bytes: "67108864", Initialization: "raw"}, "generic-capacity-raw")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	snap := s.Describe(f.Snapshot(context.Background(), true))
	r, ok := snap.Resource("lv:" + pool.PoolUUID)
	if !ok {
		t.Fatal("pool missing")
	}
	total, _ := blockBytes(r)
	if r.Details["systemVolumeAvailableBytes"] != fmt.Sprint(total-67108864) {
		t.Fatal(r.Details)
	}
	allowed := map[string]bool{}
	for _, op := range r.Operations {
		allowed[op.Name] = op.Allowed
	}
	if allowed["create-system-volume"] || !allowed["create-system-volume-raw"] || !allowed["create-system-volume-format"] {
		t.Fatal(allowed)
	}
	raw, _, err := store.Load()
	if err != nil || len(raw.Volumes) != 1 {
		t.Fatal(raw, err)
	}
}

func TestGenericOwnedBindingAndPlanRejectUnknownOrProtectedFilesystem(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	f.mu.Lock()
	f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "mount", State: "ready"}, inventory.Capability{Feature: "ext4-mount", State: "ready"}, inventory.Capability{Feature: "persistent-mount", State: "ready"})
	f.mu.Unlock()
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864", Name: "核对卷", Initialization: "format"}, "generic-proof-volume")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	r, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	v := r.Volumes[0]
	for _, kind := range []string{"duplicate", "protected", "readonly", "foreign", "uuid"} {
		t.Run(kind, func(t *testing.T) {
			snap := f.Snapshot(context.Background(), true)
			lv, _ := snap.Resource("lv:volume1")
			for i := range snap.Resources {
				x := &snap.Resources[i]
				if x.Kind != "filesystem" {
					continue
				}
				switch kind {
				case "protected":
					x.Protected = true
				case "readonly":
					x.ReadOnly = true
				case "uuid":
					x.Identity.UUID = "different"
				case "duplicate":
					copy := *x
					copy.ID = "duplicate"
					snap.Resources = append(snap.Resources, copy)
				}
			}
			if kind == "foreign" {
				lv.Owner = "incus"
			}
			if _, err := ownedFilesystemBinding(snap, lv, v); err == nil {
				t.Fatal("unsafe binding accepted", kind)
			}
		})
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		if f.s.Resources[i].ID == "lv:volume1" {
			f.s.Resources[i].Owner = "incus"
		}
	}
	f.mu.Unlock()
	if _, err = s.Preflight(context.Background(), []Draft{{Kind: "mount-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("generic route accepted Incus volume")
	}
}
