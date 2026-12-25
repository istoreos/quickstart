package raidrestore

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

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidmetadata"
)

const testUUID = "11111111:22222222:33333333:44444444"

type testReader struct {
	mu sync.Mutex
	s  inventory.Snapshot
}

func (r *testReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := json.Marshal(r.s)
	var result inventory.Snapshot
	_ = json.Unmarshal(raw, &result)
	return result
}

type testProvider struct {
	mu                            sync.Mutex
	members                       map[string]Member
	readErr, assembleErr, saveErr error
	assembled                     []string
	saved                         []mdadmconfig.Array
}

func (p *testProvider) Member(_ context.Context, _ inventory.Snapshot, r inventory.Resource) (Member, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.members[r.ID]
	m.Resource = r
	return m, p.readErr
}
func (p *testProvider) Configured(context.Context) ([]mdadmconfig.Array, error) {
	return []mdadmconfig.Array{}, nil
}
func (p *testProvider) Assemble(_ context.Context, g Group, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.assembled = append(p.assembled, g.UUID)
	return p.assembleErr
}
func (p *testProvider) Save(_ context.Context, a mdadmconfig.Array) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.saved = append(p.saved, a)
	return p.saveErr
}
func fixture(t *testing.T) (*Service, *testReader, *testProvider) {
	t.Helper()
	r := &testReader{s: inventory.Snapshot{ReadState: inventory.Fresh, Capabilities: []inventory.Capability{{Feature: "raid", State: "ready"}}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		r.s.Sources = append(r.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	p := &testProvider{members: map[string]Member{}}
	size := "268435456"
	for i := 0; i < 4; i++ {
		uuid := testUUID
		if i > 1 {
			uuid = "aaaaaaaa:bbbbbbbb:cccccccc:dddddddd"
		}
		id := fmt.Sprintf("disk:%d", i)
		resource := inventory.Resource{ID: id, Kind: "disk", CurrentPath: fmt.Sprintf("/dev/loop%d", i+90), Identity: inventory.Identity{Reliable: true, Key: "test-image:" + id}, Revision: "original", ReadState: inventory.Fresh, Filesystem: "linux_raid_member", Owner: "foreign", Capacity: inventory.Capacity{BlockBytes: &size}, Details: map[string]string{"logicalSectorBytes": "512", "filesystemUUID": uuid}}
		r.s.Resources = append(r.s.Resources, resource)
		p.members[id] = Member{Resource: resource, UUID: uuid, DeviceUUID: fmt.Sprint(i), Metadata: "1.2", Level: "raid1", Devices: 2, Role: i % 2, Events: "20", DataOffset512: "2048", Component512: "522240", Clean: true, CompleteRoles: true}
	}
	dir, e := os.MkdirTemp("/tmp", "quickstart-raid-restore-test-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return New(r, execution.New(r, filepath.Join(dir, "tasks")), p), r, p
}
func wait(t *testing.T, s *Service, id string) execution.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, e := s.tasks.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("stuck task")
	return execution.Task{}
}
func TestDiscoveryHasNoAssemblyOrConfigurationAndApplyOnlySelectedUUID(t *testing.T) {
	s, _, p := fixture(t)
	d := s.Discover(context.Background())
	if len(d.Groups) != 2 || !d.Groups[0].Eligible || len(p.assembled) != 0 || len(p.saved) != 0 {
		t.Fatal(d)
	}
	preview, e := s.Preview(context.Background(), testUUID, true)
	if e != nil {
		t.Fatal(e)
	}
	if len(preview.Plan.Request.Targets) != 2 {
		t.Fatal("wrong scope")
	}
	for _, target := range preview.Plan.Request.Targets {
		if target.ID != "disk:0" && target.ID != "disk:1" {
			t.Fatal("unselected UUID included")
		}
	}
	task, e := s.Apply(context.Background(), preview.Plan, "selected-original-key", testUUID, true)
	if e != nil {
		t.Fatal(e)
	}
	done := wait(t, s, task.ID)
	if done.State != "succeeded" {
		t.Fatal(done)
	}
	again, e := s.Apply(context.Background(), preview.Plan, "selected-original-key", testUUID, true)
	if e != nil || again.ID != task.ID || len(p.assembled) != 1 || len(p.saved) != 1 || p.saved[0].UUID != testUUID {
		t.Fatal(again, e, p)
	}
}
func TestRawMetadataChangeWithUnchangedInventoryCannotAssemble(t *testing.T) {
	s, _, p := fixture(t)
	preview, e := s.Preview(context.Background(), testUUID, true)
	if e != nil {
		t.Fatal(e)
	}
	p.mu.Lock()
	for id, m := range p.members {
		if m.UUID == testUUID {
			m.Events = "21"
			p.members[id] = m
		}
	}
	p.mu.Unlock()
	task, e := s.Apply(context.Background(), preview.Plan, "selected-changed-metadata", testUUID, true)
	if e != nil {
		t.Fatal(e)
	}
	if done := wait(t, s, task.ID); done.State != "failed" || len(p.assembled) != 0 || len(p.saved) != 0 {
		t.Fatal(done, p)
	}
}
func TestPermissionConfirmationAndPartialConfigurationFailure(t *testing.T) {
	s, _, p := fixture(t)
	if _, e := s.Preview(context.Background(), testUUID, false); e == nil {
		t.Fatal("permission bypass")
	}
	preview, e := s.Preview(context.Background(), testUUID, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Apply(context.Background(), preview.Plan, "selected-wrong-confirm", "other", true); e == nil {
		t.Fatal("wrong UUID accepted")
	}
	p.saveErr = errors.New("save failed")
	task, e := s.Apply(context.Background(), preview.Plan, "selected-partial-config", testUUID, true)
	if e != nil {
		t.Fatal(e)
	}
	done := wait(t, s, task.ID)
	if done.State != "failed" || done.Steps[0].State != "succeeded" || done.Steps[1].State != "failed" || len(p.assembled) != 1 {
		t.Fatal(done, p)
	}
	if _, e = s.Apply(context.Background(), preview.Plan, "selected-partial-config", testUUID, true); e != nil || len(p.assembled) != 1 {
		t.Fatal("partial replayed", e)
	}
}
func TestFailedOrReadOnlyMembersRemainVisibleButUnavailable(t *testing.T) {
	s, r, p := fixture(t)
	p.readErr = errors.New("device read failed")
	d := s.Discover(context.Background())
	if len(d.Groups) != 2 || d.Groups[0].Eligible {
		t.Fatal(d)
	}
	p.readErr = nil
	r.mu.Lock()
	r.s.Resources[0].ReadOnly = true
	r.mu.Unlock()
	if _, e := s.Preview(context.Background(), testUUID, true); e == nil {
		t.Fatal("readonly accepted")
	}
}
func TestDigestNeverStripsOriginalResources(t *testing.T) {
	s, _, _ := fixture(t)
	group := s.Discover(context.Background()).Groups[0]
	path := group.Members[0].Resource.CurrentPath
	_ = groupDigest(group)
	if group.Members[0].Resource.CurrentPath != path || path == "" {
		t.Fatal("digest mutated source proof")
	}
}

func (p *testProvider) Facts(_ context.Context, _ inventory.Snapshot, _ inventory.Resource) (raidmetadata.ReplacementFacts, error) {
	return raidmetadata.ReplacementFacts{}, nil
}
