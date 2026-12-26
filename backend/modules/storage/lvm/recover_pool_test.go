package lvm

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// A lost registry must never make an arbitrary VG writable. Recovery is an
// explicit, signed action limited to the exact empty pool created by Quickstart.
func legacyEmptyPool(t *testing.T) (*Service, *fixture, string) {
	t.Helper()
	s, f, store, _, pool := ownedFixture(t)
	if err := os.Remove(store.Path); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	for i := range f.s.Resources {
		f.s.Resources[i].Owner = "unknown"
		delete(f.s.Resources[i].Details, "systemOwnershipState")
	}
	for i := range f.s.Sources {
		if f.s.Sources[i].ID == "system-ownership" {
			f.s.Sources[i].ReadState = inventory.Unavailable
		}
	}
	f.mu.Unlock()
	return s, f, "lv:" + pool.PoolUUID
}

func TestRecoverLegacyEmptyPoolRequiresExplicitPlan(t *testing.T) {
	s, _, target := legacyEmptyPool(t)
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "delete-system-pool", ResourceID: target}}, true); err == nil {
		t.Fatal("unregistered pool could be deleted directly")
	}
	preview, err := s.Preflight(context.Background(), []Draft{{Kind: "recover-system-pool", ResourceID: target}}, true)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(preview.Plan)
	if err != nil {
		t.Fatal(err)
	}
	var decoded execution.Plan
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := s.tasks.Validate(context.Background(), decoded, true); err != nil {
		t.Fatal("signed recovery plan failed wire round-trip", err)
	}
	if _, raw, err := s.store.Load(); err != nil || raw != nil {
		t.Fatal("preflight wrote registry", err)
	}
	task, err := s.Apply(context.Background(), preview.Plan, "legacy-recovery", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if task = terminal(t, s.tasks, task.ID); task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, raw, err := s.store.Load()
	if err != nil || raw == nil || len(registry.Pools) != 1 || len(registry.Volumes) != 0 || registry.Pools[0].PoolUUID != "pool1" {
		t.Fatal("recovery did not register the original empty pool", registry, err)
	}
}

func TestRecoverLegacyPoolRejectsChangedOrOccupiedLayout(t *testing.T) {
	for _, scenario := range []string{"different-vg-name", "different-tag", "used-blocks", "mounted", "foreign-volume", "unreadable-thin"} {
		t.Run(scenario, func(t *testing.T) {
			s, f, target := legacyEmptyPool(t)
			f.mu.Lock()
			switch scenario {
			case "different-vg-name":
				f.s.Resources[1].Name = "other"
			case "different-tag":
				f.s.Resources[1].Details["vgTags"] = "other"
			case "used-blocks":
				f.s.Resources[2].Details["thinDataUsedBlocks"] = "1"
			case "mounted":
				f.s.Resources[0].Mounts = []string{"/mnt/in-use"}
			case "foreign-volume":
				r := baseResource("lv:unexpected", "lv", "unexpected")
				r.Details["vgUUID"] = "vg1"
				f.s.Resources = append(f.s.Resources, r)
			case "unreadable-thin":
				f.s.Resources[2].Details["thinStatusState"] = "unavailable"
			}
			f.mu.Unlock()
			if _, err := s.Preflight(context.Background(), []Draft{{Kind: "recover-system-pool", ResourceID: target}}, true); err == nil {
				t.Fatal("unsafe legacy pool was admitted")
			}
		})
	}
}
