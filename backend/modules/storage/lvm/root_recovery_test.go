package lvm

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func rootRecoveryFixture(t *testing.T) (inventory.Snapshot, ownership.SandboxRoot) {
	t.Helper()
	s, f, store, tasks, pool := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Bytes: "67108864", Initialization: "format", Name: "根卷"}, "root-point-admission")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	v := registry.Volumes[0]
	v.Initialization = "raw"
	pool.Source.Key = "serial:root-owned"
	root := ownership.SandboxRoot{Version: 1, Phase: "active", TaskID: strings.Repeat("a", 64), BeforeBootID: "11111111-1111-4111-8111-111111111111", ObservedBootID: "22222222-2222-4222-8222-222222222222", FirmwareID: strings.Repeat("b", 64), BaseUUID: "33333333-3333-4333-8333-333333333333", UpdatedAt: "2026-12-01T00:00:00Z", Pool: pool, Volume: v}
	base := f.Snapshot(context.Background(), true)
	base.RootSandboxTask = root.TaskID
	base.Sources = append(base.Sources, inventory.Source{ID: "root-sandbox", ReadState: inventory.Fresh})
	for i := range base.Resources {
		r := &base.Resources[i]
		if r.Kind == "disk" && r.ID == "source" {
			r.Identity.Key = pool.Source.Key
		}
		if r.ID == "lv:"+v.UUID {
			r.Protected = true
			r.Details["rootSandboxClaim"], r.Details["rootSandboxTask"], r.Details["rootSandboxPhase"] = v.ID, root.TaskID, "active"
		}
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:"+v.UUID {
			r.Details["majorMinor"] = "253:77"
		}
	}
	return base, root
}

func TestRootRecoveryAdmissionIsSeparateFromGenericAndRequiresExactLiveOwner(t *testing.T) {
	base, root := rootRecoveryFixture(t)
	pool, v := root.Pool, root.Volume
	if _, err := InspectRootRecovery(base, root); err != nil {
		t.Fatal("valid root observation rejected", err)
	}
	if _, err := InspectRecovery(base, pool, v); err == nil {
		t.Fatal("generic recovery acquired root permission")
	}
	for _, change := range []string{"unprotected", "wrong-claim", "wrong-task", "stale-owner", "wrong-fs", "bad-geometry", "read-only"} {
		var changed inventory.Snapshot
		// JSON-free explicit cloning keeps metadata mutations out of the base.
		changed = base
		changed.Resources = append([]inventory.Resource(nil), base.Resources...)
		changed.Sources = append([]inventory.Source(nil), base.Sources...)
		for i := range changed.Resources {
			r := &changed.Resources[i]
			details := map[string]string{}
			for k, v := range r.Details {
				details[k] = v
			}
			r.Details = details
			if r.ID == "lv:"+v.UUID {
				switch change {
				case "unprotected":
					r.Protected = false
				case "wrong-claim":
					r.Details["rootSandboxClaim"] = "other"
				case "wrong-task":
					r.Details["rootSandboxTask"] = "other"
				case "read-only":
					r.ReadOnly = true
				}
			}
			if r.Kind == "filesystem" {
				switch change {
				case "wrong-fs":
					r.Identity.UUID = "other"
				case "bad-geometry":
					r.Details["ext4GeometryState"] = "unknown"
				}
			}
		}
		if change == "stale-owner" {
			changed.Sources[len(changed.Sources)-1].ReadState = inventory.Stale
		}
		if _, err := InspectRootRecovery(changed, root); err == nil {
			t.Fatal("changed root admitted", change)
		}
	}
	typeOf := reflect.TypeOf(&RootRecoverySession{})
	for _, name := range []string{"FormatVolume", "GrowVolume", "DeleteVolume", "CreatePV", "CreateVG", "RestoreRecoverySnapshot"} {
		if _, ok := typeOf.MethodByName(name); ok {
			t.Fatal("root point session exposes unrelated mutation", name)
		}
	}
}
