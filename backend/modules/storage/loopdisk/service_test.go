package loopdisk

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeReader struct{ s inventory.Snapshot }

func (r *fakeReader) Snapshot(context.Context, bool) inventory.Snapshot { return r.s }

type fakeProvider struct {
	mu      sync.Mutex
	store   filebacking.Store
	calls   int
	devices map[string][]string
	fail    bool
}

func (p *fakeProvider) Prerequisites() error { return nil }
func (p *fakeProvider) Carrier(context.Context, inventory.Snapshot, Draft) (filebacking.Carrier, error) {
	return filebacking.Carrier{ResourceID: "fs", UUID: "uuid", MountPoint: "/mnt/carrier", Identity: "fs:key", RootInode: 2}, nil
}
func (p *fakeProvider) Inspect(_ context.Context, image filebacking.Image) (Item, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return Item{Image: image, Devices: append([]string{}, p.devices[image.ID]...), Consumers: []string{}, State: "detached"}, nil
}
func (p *fakeProvider) Validate(context.Context, inventory.Snapshot, Parameters) error { return nil }
func (p *fakeProvider) Execute(ctx context.Context, params Parameters) (filebacking.Image, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !lease.Held(ctx) {
		return params.Image, errors.New("lease missing")
	}
	st, _, e := p.store.Load()
	if e != nil {
		return params.Image, e
	}
	if st.Images[params.Image.ID].Phase != "updating" && params.Action != "attach" {
		return params.Image, errors.New("intent missing before mutation")
	}
	p.calls++
	image := params.Image
	image.Inode = 42
	image.ParentInode = 2
	if p.fail {
		return image, errors.New("injected failure after file creation")
	}
	switch params.Action {
	case "create", "import", "attach":
		p.devices[image.ID] = []string{"/dev/loop99"}
		image.Phase = "attached"
	case "detach":
		delete(p.devices, image.ID)
		image.Phase = "detached"
		image.AutoAttach = false
	}
	return image, nil
}
func serviceFixture(t *testing.T) (*Service, *execution.Manager, *fakeProvider, *fakeReader) {
	t.Helper()

	r := &fakeReader{s: inventory.Snapshot{ReadState: inventory.Fresh}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		r.s.Sources = append(r.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	r.s.Resources = []inventory.Resource{{ID: "fs", Kind: "filesystem", Filesystem: "ext4", Identity: inventory.Identity{Key: "fs:key", Reliable: true, UUID: "uuid"}, ReadState: inventory.Fresh, CurrentPath: "/dev/sdb1", Mounts: []string{"/mnt/carrier"}, Owner: "system"}}
	m := execution.New(r, filepath.Join(privateDir(t), "tasks"))
	store := filebacking.Store{Path: filepath.Join(privateDir(t), "images.json")}
	p := &fakeProvider{store: store, devices: map[string][]string{}}
	return New(r, m, p, store), m, p, r
}
func waitTask(t *testing.T, m *execution.Manager, id string) execution.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, e := m.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task did not terminate")
	return execution.Task{}
}
func TestJournalledLifecycleAndLostResponseReplay(t *testing.T) {
	s, m, p, _ := serviceFixture(t)
	ctx := context.Background()
	d := Draft{Action: "create", Name: "磁盘一", Purpose: "test", Bytes: "67108864", Allocation: "reserved"}
	if _, e := s.Preflight(ctx, d, false); e == nil {
		t.Fatal("unprivileged preview accepted")
	}
	preview, e := s.Preflight(ctx, d, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p.store.Path); !os.IsNotExist(e) {
		t.Fatal("preview wrote registry")
	}
	if _, e = s.Apply(ctx, preview.Plan, "loop-not-acked", "", false, true); e == nil {
		t.Fatal("missing acknowledgement accepted")
	}
	task, e := s.Apply(ctx, preview.Plan, "loop-lost-response", "", true, true)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitTask(t, m, task.ID); done.State != "succeeded" {
		t.Fatal(done)
	}
	again, e := s.Apply(ctx, preview.Plan, "loop-lost-response", "", true, true)
	if e != nil || again.ID != task.ID {
		t.Fatal(again, e)
	}
	p.mu.Lock()
	calls := p.calls
	p.mu.Unlock()
	if calls != 1 {
		t.Fatal("request replay mutated", calls)
	}
	st, _, e := p.store.Load()
	if e != nil || st.Images[preview.Image.ID].Inode != 42 {
		t.Fatal(st, e)
	}
	for _, action := range []string{"detach", "delete"} {
		next, e := s.Preflight(ctx, Draft{Action: action, ID: preview.Image.ID}, true)
		if e != nil {
			t.Fatal(e)
		}
		typed := next.Confirmation
		if action == "detach" && next.Image.AutoAttach {
			t.Fatal("detach preview promises automatic association that execution disables")
		}
		if action == "delete" {
			if typed != "磁盘一" {
				t.Fatal("delete did not require exact image name")
			}
			if _, e = s.Apply(ctx, next.Plan, "loop-bad-delete", "wrong", true, true); e == nil {
				t.Fatal("wrong confirmation accepted")
			}
		}
		task, e = s.Apply(ctx, next.Plan, "loop-"+action+"-original", typed, true, true)
		if e != nil {
			t.Fatal(e)
		}
		if done := waitTask(t, m, task.ID); done.State != "succeeded" {
			t.Fatal(done)
		}
	}
	st, _, e = p.store.Load()
	if e != nil || len(st.Images) != 0 {
		t.Fatal(st, e)
	}
}
func TestPartialFailureRetainedAndUnfinishedNeverRestored(t *testing.T) {
	s, m, p, _ := serviceFixture(t)
	p.fail = true
	preview, e := s.Preflight(context.Background(), Draft{Action: "create", Name: "partial", Purpose: "test", Bytes: "67108864", Allocation: "sparse", AutoAttach: true}, true)
	if e != nil {
		t.Fatal(e)
	}
	task, e := s.Apply(context.Background(), preview.Plan, "loop-partial-failure", "", true, true)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitTask(t, m, task.ID); done.State != "failed" {
		t.Fatal(done)
	}
	st, raw, e := p.store.Load()
	if e != nil {
		t.Fatal(e)
	}
	image := st.Images[preview.Image.ID]
	if image.Phase != "failed" || image.Inode != 42 || !strings.Contains(image.LastError, "injected") {
		t.Fatal("partial identity lost", image)
	}
	image.Phase = "updating"
	st.Images[image.ID] = image
	if _, e = p.store.Save(st, raw); e != nil {
		t.Fatal(e)
	}
	p.fail = false
	if e = s.Restore(context.Background()); e != nil {
		t.Fatal(e)
	}
	p.mu.Lock()
	calls := p.calls
	p.mu.Unlock()
	if calls != 1 {
		t.Fatal("unfinished task replayed", calls)
	}
}
func TestRegistryChangeInvalidatesAdmittedPlanBeforeEffects(t *testing.T) {
	s, m, p, _ := serviceFixture(t)
	preview, e := s.Preflight(context.Background(), Draft{Action: "create", Name: "changed", Purpose: "test", Bytes: "67108864", Allocation: "sparse"}, true)
	if e != nil {
		t.Fatal(e)
	}
	st, raw, e := p.store.Load()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.store.Save(st, raw); e != nil {
		t.Fatal(e)
	}
	task, e := s.Apply(context.Background(), preview.Plan, "loop-registry-changed", "", true, true)
	if e != nil {
		t.Fatal(e)
	}
	if done := waitTask(t, m, task.ID); done.State != "failed" || !strings.Contains(done.Steps[0].Error, "LOOP_REGISTRY_CHANGED") {
		t.Fatal(done)
	}
	if p.calls != 0 {
		t.Fatal("write ran on changed registry")
	}
}
func TestBusyAndUnknownDescendantsBlockDetachment(t *testing.T) {
	base := inventory.Snapshot{Resources: []inventory.Resource{{ID: "disk", Kind: "disk", CurrentPath: "/dev/loop9", ReadState: inventory.Fresh}, {ID: "part", Kind: "partition", Parents: []string{"disk"}, ReadState: inventory.Fresh}, {ID: "fs", Kind: "filesystem", Parents: []string{"part"}, ReadState: inventory.Fresh, Mounts: []string{"/mnt/data"}}}}
	users, e := busy(base, []string{"/dev/loop9"})
	if e != nil || len(users) != 1 {
		t.Fatal(users, e)
	}
	base.Resources[2].Mounts = nil
	base.Resources[1].ReadState = inventory.Stale
	if _, e = busy(base, []string{"/dev/loop9"}); e == nil {
		t.Fatal("unknown descendant ignored")
	}
	if _, e = busy(base, []string{"/dev/loop10"}); e == nil {
		t.Fatal("missing kernel fact ignored")
	}
}
func TestBootFilesNeverOverwriteAdminOrFollowSymlink(t *testing.T) {

	path := filepath.Join(privateDir(t), "owned")
	if e := installOwnedFile(path, "version 1\n", 0755); e != nil {
		t.Fatal(e)
	}
	if e := installOwnedFile(path, "version 1\n", 0755); e != nil {
		t.Fatal(e)
	}
	if e := installOwnedFile(path, "version 2\n", 0755); e == nil {
		t.Fatal("different owner content overwritten")
	}
	other := path + "-link"
	if e := os.Symlink(path, other); e != nil {
		t.Fatal(e)
	}
	if e := installOwnedFile(other, "version 1\n", 0755); e == nil {
		t.Fatal("symlink followed")
	}
	raw, e := os.ReadFile(path)
	if e != nil || string(raw) != "version 1\n" {
		t.Fatal(string(raw), e)
	}
}

func privateDir(t *testing.T) string {
	t.Helper()
	path, e := os.MkdirTemp("/tmp", "quickstart-loop-test-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(path) })
	return path
}
func TestBootWaitsOnlyForSharedLeaseAndHonoursDeadline(t *testing.T) {
	calls := 0
	if e := restoreWithRetry(context.Background(), func() error {
		calls++
		if calls < 3 {
			return execution.ErrBusy
		}
		return nil
	}); e != nil || calls != 3 {
		t.Fatal(e, calls)
	}
	failure := errors.New("source changed")
	calls = 0
	if e := restoreWithRetry(context.Background(), func() error { calls++; return failure }); !errors.Is(e, failure) || calls != 1 {
		t.Fatal("disk failure retried", e, calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := restoreWithRetry(ctx, func() error { return execution.ErrBusy }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestUnfinishedImageCannotGainAuthorityFromPathAlone(t *testing.T) {
	for _, action := range []string{"attach", "detach", "forget", "delete"} {
		e := (Native{}).Validate(context.Background(), inventory.Snapshot{}, Parameters{Action: action, Image: filebacking.Image{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Inode: 0, ParentInode: 2}})
		if e == nil || !strings.Contains(e.Error(), "LOOP_PARTIAL_IDENTITY") {
			t.Fatal(action, e)
		}
	}
}
