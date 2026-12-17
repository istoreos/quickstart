package lvm

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"path/filepath"
	"testing"
)

type createdWithoutResult struct{ *fixture }

func (p createdWithoutResult) Open(ctx context.Context, r inventory.Resource, check func(context.Context) error) (Bound, error) {
	if _, err := p.fixture.Open(ctx, r, check); err != nil {
		return nil, err
	}
	return p, nil
}
func (p createdWithoutResult) CreateVolume(ctx context.Context, pool ownership.Pool, v ownership.Volume, bytes uint64) error {
	if err := p.fixture.CreateVolume(ctx, pool, v, bytes); err != nil {
		return err
	}
	return errors.New("injected lost result after successful lvcreate")
}

func TestInterruptedLVCreationReconcilesTaggedResultWithoutRecreating(t *testing.T) {
	s, f, store, tasks, pool := ownedFixture(t)
	s.provider = createdWithoutResult{f}
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Name: "重启核对", Bytes: "67108864", Initialization: "raw"}, "generic-lost-lvcreate-result")
	if task.State != "failed" {
		t.Fatal(task)
	}
	r, _, err := store.Load()
	if err != nil || len(r.Volumes) != 1 || r.Volumes[0].UUID != "" || r.Volumes[0].State != "preparing" {
		t.Fatal(r, err)
	}
	for _, change := range []string{"missing-tag", "wrong-size", "signature", "other-owner"} {
		t.Run(change, func(t *testing.T) {
			snap := f.Snapshot(context.Background(), true)
			lv, _ := snap.Resource("lv:volume1")
			switch change {
			case "missing-tag":
				lv.Details["lv_tags"] = pool.Tag
			case "wrong-size":
				lv.Capacity.BlockBytes = str(32 * 1024 * 1024)
			case "signature":
				lv.Filesystem = "ext4"
			case "other-owner":
				lv.Owner = "incus"
			}
			if _, err := pendingVolume(snap, r, r.Volumes[0], lv); err == nil {
				t.Fatal("unproven result adopted", change)
			}
		})
	}
	// Drop service/manager memory; retain only inventory and durable files.
	restartedTasks := execution.New(f, filepath.Join(filepath.Dir(store.Path), "tasks"))
	restarted := New(f, restartedTasks, f, store)
	restarted.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	task = runVolume(t, restarted, restartedTasks, Draft{Kind: "finish-system-volume", ResourceID: "lv:volume1"}, "generic-reconcile-after-restart")
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	r, _, err = store.Load()
	if err != nil || r.Volumes[0].UUID != "volume1" || r.Volumes[0].State != "ready" {
		t.Fatal(r, err)
	}
	count := 0
	for _, call := range f.calls {
		if call == "create-volume" {
			count++
		}
		if call == "format-volume" {
			t.Fatal("raw continuation formatted the LV")
		}
	}
	if count != 1 {
		t.Fatal("LV creation replayed", f.calls)
	}
}
