package lvm

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestOrdinaryVolumeLifecycleAlongsideProtectedRoot(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	root := ownership.Volume{ID: "root", PoolID: pool.ID, Name: "vol_root", UUID: "root-uuid", Purpose: "generic", Initialization: "raw", State: "ready", ReservationBytes: "67108864", FSUUID: "11111111-1111-4111-8111-111111111111"}
	registry, raw, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	registry.Volumes = append(registry.Volumes, root)
	if err = store.Save(registry, raw); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		f.s.Resources[i].Protected = true
	}
	r := baseResource("lv:"+root.UUID, "lv", root.Name)
	r.Owner, r.Protected, r.Filesystem = "system", true, "ext4"
	r.Parents = []string{"lv:" + pool.PoolUUID}
	r.Capacity.BlockBytes = str(67108864)
	r.Details = map[string]string{"vgUUID": pool.VGUUID, "segtype": "thin", "pool_lv": pool.PoolName, "lv_tags": pool.Tag, "systemOwnershipState": "verified", "rootSandboxClaim": root.ID, "holdersState": "fresh"}
	r.Mounts = []string{"/ext_overlay"}
	f.s.Resources = append(f.s.Resources, r)
	f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "mount", State: "ready"}, inventory.Capability{Feature: "ext4-mount", State: "ready"}, inventory.Capability{Feature: "persistent-mount", State: "ready"})
	f.mu.Unlock()
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	for i, draft := range []Draft{
		{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "33554432", Name: "普通数据", Initialization: "mount"},
		{Kind: "unmount-system-volume", ResourceID: "lv:volume1"},
		{Kind: "mount-system-volume", ResourceID: "lv:volume1", MountPoint: "/mnt/peer"},
	} {
		task := runVolume(t, s, tasks, draft, []string{"shared-create", "shared-unmount", "shared-mount"}[i])
		if task.State != "succeeded" {
			t.Fatalf("%s: %+v", draft.Kind, task)
		}
	}
	for _, kind := range []string{"initialize-system-volume", "unmount-system-volume", "delete-system-volume", "grow-system-volume"} {
		draft := Draft{Kind: kind, ResourceID: r.ID}
		if kind == "grow-system-volume" {
			draft.Bytes = "134217728"
		}
		if kind == "initialize-system-volume" {
			draft.Initialization = "format"
		}
		_, err = s.Preflight(context.Background(), []Draft{draft}, true)
		if err == nil {
			t.Fatalf("root admitted: %s", kind)
		}
	}
	actual, _ := f.Snapshot(context.Background(), true).Resource(r.ID)
	if !actual.Protected || actual.Identity != r.Identity || len(actual.Mounts) != 1 || actual.Mounts[0] != "/ext_overlay" {
		t.Fatal("root changed", actual)
	}
}

func TestVolumeNamespaceCannotInitializePoolOrSelectAnotherVolume(t *testing.T) {
	p := ownership.Pool{ID: "pool", VGUUID: "vg"}
	v := ownership.Volume{ID: "peer", PoolID: "pool", UUID: "peer-uuid", Name: "vol_peer", FSUUID: "peer-fs"}
	s := &Session{volumeNamespace: &volumeNamespace{pool: p, volume: &v}}
	ctx := context.Background()
	for _, run := range []func() error{
		func() error { return s.CreatePV(ctx, p) }, func() error { return s.CreateVG(ctx, p) },
		func() error { return s.CreatePool(ctx, p, 0, 0, 0) }, func() error { return s.SetFullPolicy(ctx, p) },
		func() error {
			return s.DeleteVolume(ctx, p, ownership.Volume{ID: "root", PoolID: p.ID, UUID: "root-uuid"})
		},
		func() error { return s.FormatVolume(ctx, inventory.Resource{ID: "lv:root-uuid"}, "11111111-1111-4111-8111-111111111111") },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "NAMESPACE") {
			t.Fatalf("shared source escaped before native I/O: %v", err)
		}
	}
}
