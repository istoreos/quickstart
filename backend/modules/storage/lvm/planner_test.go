package lvm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type fixture struct {
	mu     sync.Mutex
	s      inventory.Snapshot
	calls  []string
	fail   string
	check  func(context.Context) error
	closed bool
	after  func(string)
}

func (f *fixture) BeginHotplugMasks(ctx context.Context, _ []string) (context.Context, func() error, error) {
	return ctx, func() error { return nil }, nil
}

func (f *fixture) Snapshot(context.Context, bool) inventory.Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(f.s)
	var s inventory.Snapshot
	json.Unmarshal(raw, &s)
	return s
}
func (f *fixture) MetadataBytes(context.Context, uint64, uint64, int) (uint64, error) {
	return 1323008, nil
}
func (*fixture) ValidateFormat(context.Context, uint64) error { return nil }
func (*fixture) GPT(context.Context, inventory.Resource) (ext4.GPT, error) {
	return ext4.GPT{}, errors.New("whole-source fixture has no GPT")
}
func (f *fixture) Open(ctx context.Context, _ inventory.Resource, check func(context.Context) error) (Bound, error) {
	if err := check(ctx); err != nil {
		return nil, err
	}
	f.check = check
	return f, nil
}
func (f *fixture) Close() { f.mu.Lock(); defer f.mu.Unlock(); f.closed = true }
func (f *fixture) mutate(ctx context.Context, stage string, change func()) error {
	if err := f.check(ctx); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, stage)
	if f.fail == stage {
		return errors.New("injected " + stage)
	}
	change()
	if f.after != nil {
		f.after(stage)
	}
	return nil
}
func str(value uint64) *string { s := fmt.Sprint(value); return &s }
func baseResource(id, kind, name string) inventory.Resource {
	return inventory.Resource{ID: id, Kind: kind, Name: name, Owner: "foreign", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: id, UUID: id[3:], Reliable: true}, Details: map[string]string{}, Mounts: []string{}, Consumers: []inventory.Consumer{}, Parents: []string{}}
}
func (f *fixture) CreatePV(ctx context.Context, p ownership.Pool) error {
	return f.mutate(ctx, "pv", func() {
		r := &f.s.Resources[0]
		r.Filesystem = "LVM2_member"
		r.Details["pvUUID"] = "pv1"
		r.Owner = "foreign"
		r.Revision = "pv-created"
		r.Consumers = []inventory.Consumer{{ID: "signature", Purpose: "已有 LVM2_member 结构，未获准接管"}}
	})
}
func (f *fixture) CreateVG(ctx context.Context, p ownership.Pool) error {
	return f.mutate(ctx, "vg", func() {
		f.s.Resources[0].Details["vgUUID"] = "vg1"
		r := baseResource("vg:vg1", "vg", p.VGName)
		r.Parents = []string{"source"}
		r.Capacity.BlockBytes = str(1020 * 1024 * 1024)
		r.Capacity.VGFreeBytes = r.Capacity.BlockBytes
		r.Details = map[string]string{"vgTags": p.Tag, "vgExtentBytes": "4194304", "pvCount": "1"}
		f.s.Resources = append(f.s.Resources, r)
	})
}
func (f *fixture) CreatePool(ctx context.Context, p ownership.Pool, data, meta, chunk uint64) error {
	return f.mutate(ctx, "pool", func() {
		for _, spec := range []struct {
			id, kind, name, role string
			size                 uint64
		}{{"pool1", "thin-pool", p.PoolName, "private", data}, {"data1", "lv", "[apps_tdata]", "private,thin,pool,data", data}, {"meta1", "lv", "[apps_tmeta]", "private,thin,pool,metadata", meta}, {"spare1", "lv", "[lvol0_pmspare]", "private,pool,spare", meta}} {
			r := baseResource("lv:"+spec.id, spec.kind, spec.name)
			r.Parents = []string{"vg:vg1"}
			r.Capacity.BlockBytes = str(spec.size)
			r.Details = map[string]string{"vgUUID": "vg1", "lv_role": spec.role, "segtype": "linear"}
			if spec.kind == "thin-pool" {
				r.Details["lv_tags"] = p.Tag
				r.Details["segtype"] = "thin-pool"
				r.Details["discards"] = "passdown"
				r.Details["chunk_size"] = fmt.Sprint(chunk)
				r.Details["lv_metadata_size"] = fmt.Sprint(meta)
				for k, v := range map[string]string{"thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "queue_if_no_space", "thinDataUsedBlocks": "0", "thinDataTotalBlocks": fmt.Sprint(data / chunk), "thinMetadataUsedBlocks": "418", "thinMetadataTotalBlocks": fmt.Sprint(meta / 4096), "thinMetadataLowWatermark": "1024"} {
					r.Details[k] = v
				}
			}
			f.s.Resources = append(f.s.Resources, r)
		}
		f.s.Resources[1].Capacity.VGFreeBytes = str(1020*1024*1024 - data - 2*meta)
	})
}
func (f *fixture) SetFullPolicy(ctx context.Context, _ ownership.Pool) error {
	return f.mutate(ctx, "full-policy", func() {
		for i := range f.s.Resources {
			if f.s.Resources[i].Kind == "thin-pool" {
				f.s.Resources[i].Details["thinFullPolicy"] = "error_if_no_space"
			}
		}
	})
}

func setup(t *testing.T) (*Service, *fixture, ownership.Store, *execution.Manager) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "quickstart-lvm-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fixture{s: inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{{ID: "source", Kind: "disk", Name: "test disk", Owner: "unknown", CurrentPath: "/dev/test-only", ReadState: inventory.Fresh, Revision: "source-initial", Identity: inventory.Identity{Key: "serial:test-only", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: str(1024 * 1024 * 1024)}, Details: map[string]string{"logicalSectorBytes": "512", "holdersState": "fresh"}, Mounts: []string{}, Consumers: []inventory.Consumer{}, Parents: []string{}}}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications", "lvm", "system-ownership"} {
		f.s.Sources = append(f.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	for _, id := range []string{"lvm", "thin", "thin-check", "thin-size", "lvm-file-lock"} {
		f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: id, State: "ready"})
	}
	store := ownership.Store{Path: filepath.Join(dir, "system-volumes.json")}
	tasks := execution.New(f, filepath.Join(dir, "tasks"))
	return New(f, tasks, f, store), f, store, tasks
}
func terminal(t *testing.T, m *execution.Manager, id string) execution.Task {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		task, err := m.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "running" && task.State != "queued" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task did not settle")
	return execution.Task{}
}

func TestCreatePoolSignedPlanRecordsActualUUIDsAndNeverReplays(t *testing.T) {
	s, f, store, tasks := setup(t)
	ctx := context.Background()
	preview, err := s.Preflight(ctx, []Draft{{Kind: "create-system-pool", ResourceID: "source"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(store.Path); !os.IsNotExist(err) {
		t.Fatal("preflight wrote registry", err)
	}
	task, err := s.Apply(ctx, preview.Plan, "lvm-success-test", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = terminal(t, tasks, task.ID)
	if task.State != "succeeded" {
		t.Fatalf("%+v", task)
	}
	r, _, err := store.Load()
	if err != nil || len(r.Pools) != 1 || r.Pools[0].PVUUID != "pv1" || r.Pools[0].VGUUID != "vg1" || r.Pools[0].PoolUUID != "pool1" || r.Pools[0].State != "ready" {
		t.Fatal(r, err)
	}
	if _, err = s.Apply(ctx, preview.Plan, "lvm-success-test", preview.Confirmation, true, true); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 4 || !f.closed {
		t.Fatal(f.calls, f.closed)
	}
}
func TestCreatePoolFailureStopsAndKeepsIntent(t *testing.T) {
	for _, stage := range []string{"pv", "vg", "pool", "full-policy"} {
		t.Run(stage, func(t *testing.T) {
			s, f, store, tasks := setup(t)
			f.fail = stage
			ctx := context.Background()
			preview, err := s.Preflight(ctx, []Draft{{Kind: "create-system-pool", ResourceID: "source"}}, true)
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.Apply(ctx, preview.Plan, "lvm-failure-"+stage, preview.Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			task = terminal(t, tasks, task.ID)
			if task.State != "failed" {
				t.Fatal(task)
			}
			r, _, err := store.Load()
			if err != nil || len(r.Pools) != 1 || r.Pools[0].State != "preparing" {
				t.Fatal(r, err)
			}
			if _, err = s.Preflight(ctx, []Draft{{Kind: "create-system-pool", ResourceID: "source"}}, true); err == nil {
				t.Fatal("partial creation offered reinitialization")
			}
			if _, err = s.Apply(ctx, preview.Plan, "lvm-failure-"+stage, preview.Confirmation, true, true); err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			expected := map[string]int{"pv": 1, "vg": 2, "pool": 3, "full-policy": 4}[stage]
			if len(f.calls) != expected || !f.closed {
				t.Fatal(f.calls, f.closed)
			}
		})
	}
}

func TestCreationRechecksScopeBetweenNativeStages(t *testing.T) {
	for _, scenario := range []string{"application", "source geometry", "unknown LV"} {
		t.Run(scenario, func(t *testing.T) {
			s, f, _, tasks := setup(t)
			f.after = func(stage string) {
				if stage != "vg" {
					return
				}
				switch scenario {
				case "application":
					f.s.Resources[0].Consumers = append(f.s.Resources[0].Consumers, inventory.Consumer{ID: "app:dockerd:new", Purpose: "new consumer"})
				case "source geometry":
					f.s.Resources[0].Capacity.BlockBytes = str(2 * 1024 * 1024 * 1024)
				case "unknown LV":
					r := baseResource("lv:foreign", "lv", "foreign")
					r.Parents = []string{"vg:vg1"}
					f.s.Resources = append(f.s.Resources, r)
				}
			}
			ctx := context.Background()
			preview, err := s.Preflight(ctx, []Draft{{Kind: "create-system-pool", ResourceID: "source"}}, true)
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.Apply(ctx, preview.Plan, "lvm-between-stages", preview.Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			task = terminal(t, tasks, task.ID)
			if task.State != "failed" {
				t.Fatal(task)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.calls) != 2 || f.calls[1] != "vg" {
				t.Fatal("later command ran", f.calls)
			}
		})
	}
}
