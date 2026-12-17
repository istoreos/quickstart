package lvm

import (
	"context"
	"fmt"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (f *fixture) CreateVolume(ctx context.Context, p ownership.Pool, v ownership.Volume, size uint64) error {
	return f.mutate(ctx, "create-volume", func() {
		r := baseResource("lv:volume1", "lv", v.Name)
		r.Owner = "system"
		r.Parents = []string{"lv:" + p.PoolUUID}
		r.CurrentPath = "/dev/fake-volume"
		r.Revision = "volume-created"
		r.Capacity.BlockBytes = str(size)
		r.Details = map[string]string{"vgUUID": p.VGUUID, "segtype": "thin", "pool_lv": p.PoolName, "origin": "", "lv_role": "public", "lv_tags": p.Tag, "kernelName": "dm-test-volume", "holdersState": "fresh", "systemOwnershipState": "verified"}
		r.Details["majorMinor"] = "253:77"
		if v.Purpose == "generic" {
			r.Details["lv_tags"] += "," + ownership.VolumeTag(v.ID)
		}
		f.s.Resources = append(f.s.Resources, r)
		for i := range f.s.Resources {
			if f.s.Resources[i].ID == "lv:"+p.PoolUUID {
				f.s.Resources[i].Consumers = append(f.s.Resources[i].Consumers, inventory.Consumer{ID: "holder:dm-test-volume"})
			}
		}
	})
}
func (f *fixture) FormatVolume(ctx context.Context, lv inventory.Resource, uuid string) error {
	return f.mutate(ctx, "format-volume", func() {
		for i := range f.s.Resources {
			if f.s.Resources[i].ID == lv.ID {
				f.s.Resources[i].Filesystem = "ext4"
				f.s.Resources[i].Revision = "volume-formatted"
			}
		}
		r := baseResource("fs:"+uuid, "filesystem", "ext4")
		r.Identity.UUID = uuid
		r.Owner = "system"
		r.Filesystem = "ext4"
		r.Parents = []string{lv.ID}
		r.CurrentPath = lv.CurrentPath
		r.Revision = "filesystem-created"
		r.Capacity.BlockBytes = lv.Capacity.BlockBytes
		r.Capacity.FilesystemBytes = lv.Capacity.BlockBytes
		r.Details = map[string]string{"ext4GeometryState": "fresh", "ext4OfflineResizeReady": "true", "ext4SuperblockState": "1", "holdersState": "fresh"}
		f.s.Resources = append(f.s.Resources, r)
	})
}
func (f *fixture) ReformatVolume(ctx context.Context, lv inventory.Resource, oldUUID, newUUID string) error {
	return f.mutate(ctx, "reformat-volume", func() {
		resources := make([]inventory.Resource, 0, len(f.s.Resources))
		for _, r := range f.s.Resources {
			if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
				if r.Identity.UUID != oldUUID {
					panic("wrong old filesystem in test")
				}
				r.ID, r.Identity.UUID, r.Revision = "fs:"+newUUID, newUUID, "filesystem-reformatted"
			}
			if r.ID == lv.ID {
				r.Revision = "volume-reformatted"
			}
			resources = append(resources, r)
		}
		f.s.Resources = resources
	})
}
func (f *fixture) VerifyFilesystem(ctx context.Context, lv inventory.Resource, uuid string) error {
	s := f.Snapshot(ctx, true)
	fs, ok := volumeFS(s, lv)
	if !ok || fs.Identity.UUID != uuid {
		return fmt.Errorf("wrong filesystem UUID")
	}
	return nil
}
func (f *fixture) GrowVolume(ctx context.Context, _ ownership.Pool, v ownership.Volume, size uint64) error {
	return f.mutate(ctx, "grow-block", func() {
		for i := range f.s.Resources {
			r := &f.s.Resources[i]
			if r.ID == "lv:"+v.UUID || r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:"+v.UUID {
				r.Capacity.BlockBytes = str(size)
				r.Revision = "grown-" + r.ID
			}
		}
	})
}
func (f *fixture) GrowFilesystem(ctx context.Context, lv inventory.Resource, _ string) error {
	return f.mutate(ctx, "grow-filesystem", func() {
		for i := range f.s.Resources {
			r := &f.s.Resources[i]
			if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
				r.Capacity.FilesystemBytes = lv.Capacity.BlockBytes
			}
		}
	})
}
func (f *fixture) DeleteVolume(ctx context.Context, p ownership.Pool, v ownership.Volume) error {
	return f.mutate(ctx, "delete-volume", func() {
		resources := []inventory.Resource{}
		for _, r := range f.s.Resources {
			if r.ID == "lv:"+v.UUID || r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:"+v.UUID {
				continue
			}
			if r.ID == "lv:"+p.PoolUUID {
				r.Consumers = []inventory.Consumer{}
			}
			resources = append(resources, r)
		}
		f.s.Resources = resources
	})
}

func ownedFixture(t *testing.T) (*Service, *fixture, ownership.Store, *execution.Manager, ownership.Pool) {
	t.Helper()
	s, f, store, tasks := setup(t)
	ctx := context.Background()
	p, err := s.Preflight(ctx, []Draft{{Kind: "create-system-pool", ResourceID: "source"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Apply(ctx, p.Plan, "owned-fixture-pool", p.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = terminal(t, tasks, task.ID)
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	r, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool := r.Pools[0]
	f.mu.Lock()
	for i := range f.s.Resources {
		f.s.Resources[i].Owner = "system"
		f.s.Resources[i].Details["systemOwnershipState"] = "verified"
	}
	f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "ext4", State: "ready"}, inventory.Capability{Feature: "ext4grow", State: "ready"})
	f.calls = []string{}
	f.mu.Unlock()
	return s, f, store, tasks, pool
}
func runVolume(t *testing.T, s *Service, tasks *execution.Manager, draft Draft, key string) execution.Task {
	t.Helper()
	ctx := context.Background()
	preview, err := s.Preflight(ctx, []Draft{draft}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Apply(ctx, preview.Plan, key, preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	return terminal(t, tasks, task.ID)
}
func TestReformatKeepsLVChangesUUIDAndCanDelete(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	created := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "generic", Name: "测试卷", Bytes: "67108864", Initialization: "format"}, "reformat-create")
	if created.State != "succeeded" {
		t.Fatal(created)
	}
	before, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	oldUUID := before.Volumes[0].FSUUID
	f.mu.Lock()
	for i := range f.s.Resources {
		if f.s.Resources[i].Kind == "filesystem" {
			f.s.Resources[i].Mounts = []string{"/mnt/test"}
		}
	}
	f.mu.Unlock()
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "reformat-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("mounted volume accepted")
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		if f.s.Resources[i].Kind == "filesystem" {
			f.s.Resources[i].Mounts = nil
			f.s.Resources[i].Details["configuredMount"] = "/mnt/test"
		}
	}
	f.mu.Unlock()
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "reformat-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("persistent mount accepted")
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		if f.s.Resources[i].Kind == "filesystem" {
			delete(f.s.Resources[i].Details, "configuredMount")
		}
	}
	f.mu.Unlock()
	preview, err := s.Preflight(context.Background(), []Draft{{Kind: "reformat-system-volume", ResourceID: "lv:volume1"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Confirmation == "" || preview.Volume == nil || preview.Volume.FSUUID == oldUUID {
		t.Fatal("missing explicit confirmation or new UUID", preview)
	}
	task, err := s.Apply(context.Background(), preview.Plan, "reformat-apply", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = terminal(t, tasks, task.ID)
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	after, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if after.Volumes[0].UUID != before.Volumes[0].UUID || after.Volumes[0].FSUUID != preview.Volume.FSUUID || after.Volumes[0].State != "ready" || after.Volumes[0].PendingFSUUID != "" {
		t.Fatal(after.Volumes[0])
	}
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "finish-reformat-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("completed format accepted again")
	}
	deleted := runVolume(t, s, tasks, Draft{Kind: "delete-system-volume", ResourceID: "lv:volume1"}, "reformat-delete")
	if deleted.State != "succeeded" {
		t.Fatal(deleted)
	}
	remaining, _, err := store.Load()
	if err != nil || len(remaining.Volumes) != 0 {
		t.Fatal(remaining, err)
	}
	_ = f
}
func TestReformatInterruptedNeverRepeatsMkfs(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	if task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "generic", Name: "测试卷", Bytes: "67108864", Initialization: "format"}, "reformat-interrupted-create"); task.State != "succeeded" {
		t.Fatal(task)
	}
	f.fail = "reformat-volume"
	if task := runVolume(t, s, tasks, Draft{Kind: "reformat-system-volume", ResourceID: "lv:volume1"}, "reformat-interrupted"); task.State != "failed" {
		t.Fatal(task)
	}
	pending, _, err := store.Load()
	if err != nil || pending.Volumes[0].State != "reformatting" || pending.Volumes[0].PendingFSUUID == "" {
		t.Fatal(pending, err)
	}
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "reformat-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("reformat replay accepted")
	}
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "finish-reformat-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("old filesystem adopted as new")
	}
	f.fail = ""
	f.mu.Lock()
	for i := range f.s.Resources {
		r := &f.s.Resources[i]
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:volume1" {
			r.ID = "fs:" + pending.Volumes[0].PendingFSUUID
			r.Identity.UUID = pending.Volumes[0].PendingFSUUID
			r.Revision = "filesystem-reformatted"
		}
		if r.ID == "lv:volume1" {
			r.Revision = "volume-reformatted"
		}
	}
	f.mu.Unlock()
	if task := runVolume(t, s, tasks, Draft{Kind: "finish-reformat-system-volume", ResourceID: "lv:volume1"}, "reformat-finish"); task.State != "succeeded" {
		t.Fatal(task)
	}
	f.mu.Lock()
	calls := append([]string{}, f.calls...)
	f.mu.Unlock()
	count := 0
	for _, call := range calls {
		if call == "reformat-volume" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("mkfs replayed", calls)
	}
	final, _, err := store.Load()
	if err != nil || final.Volumes[0].State != "ready" || final.Volumes[0].FSUUID != pending.Volumes[0].PendingFSUUID {
		t.Fatal(final, err)
	}
}
func TestVolumeCreatePartialFilesystemGrowAndExplicitFilesystemOnlyRecovery(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "67108864"}, "volume-create-test")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	r, _, err := store.Load()
	if err != nil || len(r.Volumes) != 1 || r.Volumes[0].State != "ready" || r.Volumes[0].UUID != "volume1" {
		t.Fatal(r, err)
	}
	f.fail = "grow-filesystem"
	task = runVolume(t, s, tasks, Draft{Kind: "grow-system-volume", ResourceID: "lv:volume1", Bytes: "134217728"}, "volume-grow-failure")
	if task.State != "failed" {
		t.Fatalf("%+v", task)
	}
	r, _, err = store.Load()
	if err != nil || r.Volumes[0].State != "growing" || r.Volumes[0].ReservationBytes != "134217728" {
		t.Fatal(r, err)
	}
	current := f.Snapshot(context.Background(), true)
	lv, _ := current.Resource("lv:volume1")
	fs, _ := volumeFS(current, lv)
	if *lv.Capacity.BlockBytes != "134217728" || *fs.Capacity.FilesystemBytes != "67108864" {
		t.Fatal(lv.Capacity, fs.Capacity)
	}
	f.fail = ""
	task = runVolume(t, s, tasks, Draft{Kind: "grow-system-filesystem", ResourceID: "lv:volume1"}, "volume-filesystem-recovery")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	f.mu.Lock()
	count := 0
	for _, call := range f.calls {
		if call == "grow-block" {
			count++
		}
	}
	f.mu.Unlock()
	if count != 1 {
		t.Fatal("block grow replayed", f.calls)
	}
	task = runVolume(t, s, tasks, Draft{Kind: "delete-system-volume", ResourceID: "lv:volume1"}, "volume-delete-test")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	r, _, err = store.Load()
	if err != nil || len(r.Volumes) != 0 {
		t.Fatal(r, err)
	}
}

func TestVolumePlansRejectOvercommitShrinkSandboxConsumersAndUnknownMetadata(t *testing.T) {
	s, f, _, tasks, pool := ownedFixture(t)
	ctx := context.Background()
	for _, draft := range []Draft{{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "sandbox", Bytes: "67108864"}, {Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: fmt.Sprint(uint64(2) * 1024 * 1024 * 1024)}} {
		if _, err := s.Preflight(ctx, []Draft{draft}, true); err == nil {
			t.Fatal("unsafe plan accepted", draft)
		}
	}
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "lighthost-management", Bytes: "67108864"}, "lighthost-management-create")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	if _, err := s.Preflight(ctx, []Draft{{Kind: "grow-system-volume", ResourceID: "lv:volume1", Bytes: "33554432"}}, true); err == nil {
		t.Fatal("shrink accepted")
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		if f.s.Resources[i].ID == "lv:volume1" {
			f.s.Resources[i].Consumers = append(f.s.Resources[i].Consumers, inventory.Consumer{ID: "app:dockerd:test"})
		}
	}
	f.mu.Unlock()
	if _, err := s.Preflight(ctx, []Draft{{Kind: "delete-system-volume", ResourceID: "lv:volume1"}}, true); err == nil {
		t.Fatal("application volume deleted")
	}
}

func TestPartialNewVolumeFinishesWithoutCreatingAnotherLV(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	f.fail = "format-volume"
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "67108864"}, "volume-create-format-failed")
	if task.State != "failed" {
		t.Fatal(task)
	}
	r, _, err := store.Load()
	if err != nil || len(r.Volumes) != 1 || r.Volumes[0].UUID != "volume1" || r.Volumes[0].State != "preparing" {
		t.Fatal(r, err)
	}
	f.fail = ""
	task = runVolume(t, s, tasks, Draft{Kind: "finish-system-volume", ResourceID: "lv:volume1"}, "volume-explicit-finish")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	creates := 0
	for _, call := range f.calls {
		if call == "create-volume" {
			creates++
		}
	}
	if creates != 1 {
		t.Fatal("created another LV", f.calls)
	}
}

func TestKnownOfflineCheckRequirementBlocksBeforeLVGrow(t *testing.T) {
	s, f, _, tasks, pool := ownedFixture(t)
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "67108864"}, "offline-check-volume-create")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		if f.s.Resources[i].Kind == "filesystem" {
			f.s.Resources[i].Details["ext4OfflineResizeReady"] = "false"
		}
	}
	before := len(f.calls)
	f.mu.Unlock()
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "grow-system-volume", ResourceID: "lv:volume1", Bytes: "134217728"}}, true); err == nil {
		t.Fatal("known offline prerequisite ignored")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != before {
		t.Fatal("preflight grew a block device", f.calls)
	}
}
