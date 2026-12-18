package lvm

import (
	"context"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (f *fixture) DeleteThinPool(ctx context.Context, _ ownership.Pool) error {
	return f.mutate(ctx, "delete-pool", func() {
		kept := f.s.Resources[:0]
		for _, r := range f.s.Resources {
			if r.Kind != "lv" && r.Kind != "thin-pool" {
				kept = append(kept, r)
			}
		}
		f.s.Resources = kept
	})
}
func (f *fixture) DeleteVG(ctx context.Context, _ ownership.Pool) error {
	return f.mutate(ctx, "delete-vg", func() {
		f.s.Resources = f.s.Resources[:1]
		delete(f.s.Resources[0].Details, "vgUUID")
	})
}
func (f *fixture) DeletePV(ctx context.Context, _ ownership.Pool) error {
	return f.mutate(ctx, "delete-pv", func() {
		delete(f.s.Resources[0].Details, "pvUUID")
		f.s.Resources[0].Filesystem = ""
		f.s.Resources[0].Consumers = nil
	})
}

func TestDeleteEmptyRegisteredPool(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	preview, err := s.Preflight(context.Background(), []Draft{{Kind: "delete-system-pool", ResourceID: "lv:" + pool.PoolUUID}}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Apply(context.Background(), preview.Plan, "delete-empty-pool", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if task = terminal(t, tasks, task.ID); task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil || len(registry.Pools) != 0 || len(f.Snapshot(context.Background(), true).Resources) != 1 {
		t.Fatal(registry, err)
	}
	if len(f.calls) != 3 || f.calls[0] != "delete-pool" || f.calls[1] != "delete-vg" || f.calls[2] != "delete-pv" {
		t.Fatal(f.calls)
	}
}

func TestDeletePoolRejectsUnknownContentsAndStopsOnFailure(t *testing.T) {
	for _, scenario := range []string{"foreign-volume", "protected", "failure"} {
		t.Run(scenario, func(t *testing.T) {
			s, f, store, tasks, pool := ownedFixture(t)
			if scenario == "foreign-volume" {
				f.mu.Lock()
				r := baseResource("lv:foreign", "lv", "foreign")
				r.Details = map[string]string{"vgUUID": pool.VGUUID, "lv_role": "public"}
				f.s.Resources = append(f.s.Resources, r)
				f.mu.Unlock()
			} else if scenario == "protected" {
				f.mu.Lock()
				f.s.Resources[0].Protected = true
				f.mu.Unlock()
			}
			preview, err := s.Preflight(context.Background(), []Draft{{Kind: "delete-system-pool", ResourceID: "lv:" + pool.PoolUUID}}, true)
			if scenario != "failure" {
				if err == nil {
					t.Fatal("unsafe pool was admitted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			f.fail = "delete-vg"
			task, err := s.Apply(context.Background(), preview.Plan, "delete-pool-fail", preview.Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			if task = terminal(t, tasks, task.ID); task.State != "failed" {
				t.Fatal(task)
			}
			registry, _, err := store.Load()
			if err != nil || len(registry.Pools) != 1 || len(f.calls) != 2 {
				t.Fatal(registry, f.calls, err)
			}
			f.fail = ""
			f.mu.Lock()
			for i := range f.s.Resources {
				f.s.Resources[i].Owner = "unknown" // Ownership display drops after thin pool removal.
			}
			f.mu.Unlock()
			resume, err := s.Preflight(context.Background(), []Draft{{Kind: "finish-delete-system-pool", ResourceID: "vg:" + pool.VGUUID}}, true)
			if err != nil {
				t.Fatal(err)
			}
			task, err = s.Apply(context.Background(), resume.Plan, "finish-delete-pool", resume.Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			if task = terminal(t, tasks, task.ID); task.State != "succeeded" {
				t.Fatal(task)
			}
			registry, _, err = store.Load()
			if err != nil || len(registry.Pools) != 0 || len(f.calls) != 4 {
				t.Fatal(registry, f.calls, err)
			}
		})
	}
}

func TestFinishDeletePoolAfterVGRemoval(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	preview, err := s.Preflight(context.Background(), []Draft{{Kind: "delete-system-pool", ResourceID: "lv:" + pool.PoolUUID}}, true)
	if err != nil {
		t.Fatal(err)
	}
	f.fail = "delete-pv"
	task, err := s.Apply(context.Background(), preview.Plan, "delete-pool-pv-fail", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if task = terminal(t, tasks, task.ID); task.State != "failed" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil || len(registry.Pools) != 1 {
		t.Fatal(registry, err)
	}
	f.fail = ""
	f.mu.Lock()
	f.s.Resources[0].Owner = "unknown"
	f.mu.Unlock()
	resume, err := s.Preflight(context.Background(), []Draft{{Kind: "finish-delete-system-pool", ResourceID: f.s.Resources[0].ID}}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err = s.Apply(context.Background(), resume.Plan, "finish-pv-only", resume.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if task = terminal(t, tasks, task.ID); task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err = store.Load()
	if err != nil || len(registry.Pools) != 0 {
		t.Fatal(registry, err)
	}
	if len(f.calls) != 4 || f.calls[3] != "delete-pv" {
		t.Fatal(f.calls)
	}
}

func TestFinishDeletePoolAfterPVRemoval(t *testing.T) {
	s, f, store, tasks, _ := ownedFixture(t)
	f.mu.Lock()
	f.s.Resources = f.s.Resources[:1]
	source := &f.s.Resources[0]
	delete(source.Details, "vgUUID")
	delete(source.Details, "pvUUID")
	source.Filesystem = ""
	source.Consumers = nil
	source.Owner = "unknown"
	id := source.ID
	f.mu.Unlock()
	resume, err := s.Preflight(context.Background(), []Draft{{Kind: "finish-delete-system-pool", ResourceID: id}}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Apply(context.Background(), resume.Plan, "finish-registry-only", resume.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if task = terminal(t, tasks, task.ID); task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil || len(registry.Pools) != 0 || len(f.calls) != 0 {
		t.Fatal(registry, f.calls, err)
	}
}
