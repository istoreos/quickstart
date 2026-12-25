package ext4

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"strings"
	"testing"
)

// The platform's early automounter mounts a recognized UUID without an fstab
// entry even while the later editor hotplug lock is held. Trigger it between
// the first observed recreated node and the following execution-fact check.
type earlyMountReader struct {
	*fakeReader
	armed    string
	reads    int
	policies map[string]bool
}

func (r *earlyMountReader) Snapshot(ctx context.Context, refresh bool) inventory.Snapshot {
	if r.armed != "" {
		r.reads++
		if r.reads == 2 {
			r.mu.Lock()
			for i := range r.s.Resources {
				v := &r.s.Resources[i]
				if v.ID == "created-1" || v.Kind == "filesystem" && v.Identity.UUID == r.armed {
					v.Mounts = []string{"/mnt/legacy-first"}
				}
			}
			r.mu.Unlock()
			r.armed = ""
		}
	}
	return r.fakeReader.Snapshot(ctx, refresh)
}

type earlyMountProvider struct {
	*batchEditorProvider
	observation *earlyMountReader
	residual    string
	cleared     bool
}

func (p *earlyMountProvider) ClearEditorRange(ctx context.Context, intent EditorRangeClear) error {
	if err := p.batchEditorProvider.ClearEditorRange(ctx, intent); err != nil {
		return err
	}
	p.cleared = true
	return nil
}

func (p *earlyMountProvider) EnsureNoAutoMount(ctx context.Context, uuid, target string) (bool, error) {
	if p.observation.policies[uuid] {
		return false, nil
	}
	if err := p.fakeProvider.ConfigureMount(ctx, uuid, target, false); err != nil {
		return false, err
	}
	p.observation.policies[uuid] = true
	return true, nil
}
func (p *earlyMountProvider) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	if err := p.batchEditorProvider.RunBlock(ctx, phase, tool, intent, args...); err != nil {
		return err
	}
	if tool == "parted" && strings.Contains(strings.Join(args, " "), "mkpart") && !p.cleared {
		r := p.reader
		r.mu.Lock()
		for i := range r.s.Resources {
			v := &r.s.Resources[i]
			if v.ID == "created-1" {
				v.Filesystem = "ext4"
				v.Details["filesystemUUID"] = p.residual
			}
		}
		r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "fs:" + p.residual, Kind: "filesystem", Name: "ext4", Filesystem: "ext4", CurrentPath: "/dev/testdisk1", Parents: []string{"created-1"}, Identity: inventory.Identity{Key: "part-1", UUID: p.residual, Reliable: true}, ReadState: inventory.Fresh, Revision: p.residual})
		r.mu.Unlock()
		if !p.observation.policies[p.residual] {
			p.observation.armed = p.residual
			p.observation.reads = 0
		}
	}
	return nil
}
func TestEditorRecreatedEXT4IsProtectedBeforeEarlyHotplugCanMount(t *testing.T) {
	r, b, _, _, _ := batchEditorFixture(t, 512)
	oldUUID := "abe72834-0000-4000-8000-000000000001"
	if err := b.layoutProvider.RunBlock(context.Background(), "fixture", "parted", BlockIntent{}, "mkpart", "8192s", "40959s"); err != nil {
		t.Fatal(err)
	}
	if err := b.layoutProvider.RunBlock(context.Background(), "fixture", "mkfs.ext4", BlockIntent{}, "-U", oldUUID, "/dev/testdisk1"); err != nil {
		t.Fatal(err)
	}
	b.calls = nil
	observer := &earlyMountReader{fakeReader: r, policies: map[string]bool{}}
	p := &earlyMountProvider{batchEditorProvider: b, observation: observer, residual: oldUUID}
	tasks := execution.New(observer, t.TempDir())
	s := New(observer, tasks, p)
	s.SetMountNamer(func(_ context.Context, path string) (string, error) {
		return "/mnt/" + strings.TrimPrefix(path, "/dev/"), nil
	})
	drafts := []EditorDraft{{ID: "remove", Kind: "delete", ResourceID: "created-1"}, {ID: "replace", Kind: "create", StartSector: "8192", Bytes: "16777216", AlignmentMiB: 4, NoMount: true}}
	ready, err := s.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RangeID: "created-1"}, true)
	if err != nil || ready.Ready == nil {
		t.Fatal(err)
	}
	preview, err := s.PreflightEditor(context.Background(), *ready.Ready, drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 0 {
		t.Fatal("preflight wrote", p.calls)
	}
	var obsolete EditorParameters
	if err = json.Unmarshal(preview.Plan.Request.Parameters, &obsolete); err != nil {
		t.Fatal(err)
	}
	for i := range obsolete.Original {
		if obsolete.Original[i].ID == obsolete.Scope.RangeID {
			obsolete.Original[i].BlockBytes = nil
			obsolete.Original[i].KernelRangeState = ""
		}
	}
	request := preview.Plan.Request
	request.Parameters, _ = json.Marshal(obsolete)
	old, err := tasks.Preflight(context.Background(), request, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyEditor(context.Background(), old, "obsolete-scope-proof", preview.Confirmation, true, true, ""); err == nil || !strings.Contains(err.Error(), "EDITOR_SCOPE_REVIEW_REQUIRED") {
		t.Fatal("old incomplete scope proof accepted", err)
	}
	if len(p.calls) != 0 {
		t.Fatal("old scope proof rejection wrote", p.calls)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "old-uuid-before-early-hook", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	task = done(t, tasks, task.ID)
	if task.State != "succeeded" {
		t.Fatal(fmt.Sprint("recreated old EXT4 was mounted before formatting: ", task.Steps))
	}
	if !observer.policies[oldUUID] {
		t.Fatal("old UUID lacks durable negative policy")
	}
}
