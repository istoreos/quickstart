package ext4

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type preparationProvider struct {
	*nativeInventoryProvider
	failAt int
}

// Unlike the older single-filesystem fake, release exactly one mount. Each
// effect retains the native provider's journal and never changes fstab/UUIDs.
func (p *preparationProvider) UnmountFilesystem(ctx context.Context, _ inventory.Resource, path string, _ writeguard.FilesystemBinding) error {
	return lease.Run(ctx, "卸载实际文件系统", func() error {
		p.calls = append(p.calls, "unmount "+path)
		if p.failAt > 0 && len(p.calls) == p.failAt {
			return fmt.Errorf("MOUNT_BUSY: fixture holder")
		}
		p.reader.mu.Lock()
		defer p.reader.mu.Unlock()
		for i := range p.reader.s.Resources {
			r := &p.reader.s.Resources[i]
			if len(r.Mounts) == 1 && r.Mounts[0] == path {
				r.Mounts = nil
				delete(r.Details, "mountRecords")
			}
		}
		return nil
	})
}

func preparationFixture(t *testing.T) (*fakeReader, *preparationProvider, *Service, *execution.Manager, string, string) {
	t.Helper()
	var fixture struct {
		Snapshot inventory.Snapshot `json:"snapshot"`
		Table    GPT                `json:"table"`
		Entries  []byte             `json:"entries"`
		DiskID   string             `json:"diskId"`
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "product", "storage-production-20261130", "M5", "partition-planning", "native-128-inventory-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.Table.Entries = fixture.Entries
	parts := map[string]bool{}
	for _, r := range fixture.Snapshot.Resources {
		if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == fixture.DiskID {
			parts[r.ID] = true
		}
	}
	if len(parts) != 128 {
		t.Fatal("native fixture must contain 128 exact partitions")
	}
	for i := range fixture.Snapshot.Resources {
		r := &fixture.Snapshot.Resources[i]
		selected := parts[r.ID] || r.Kind == "filesystem" && len(r.Parents) == 1 && parts[r.Parents[0]]
		if !selected {
			continue
		}
		target := "/mnt/" + filepath.Base(r.CurrentPath)
		r.Mounts = []string{target}
		if r.Details == nil {
			r.Details = map[string]string{}
		}
		major := r.Details["majorMinor"]
		if major == "" && len(r.Parents) == 1 {
			parent, _ := fixture.Snapshot.Resource(r.Parents[0])
			major = parent.Details["majorMinor"]
		}
		r.Details["mountRecords"] = inventory.MountRecords([]byte(fmt.Sprintf("601 1 %s / %s rw,relatime shared:2 - ext4 %s rw,errors=remount-ro\n", major, target, r.CurrentPath)), major)
	}
	r := &fakeReader{s: fixture.Snapshot}
	_, b, _, _, _ := batchEditorFixture(t, fixture.Table.Sector)
	b.reader = r
	p := &preparationProvider{nativeInventoryProvider: &nativeInventoryProvider{batchEditorProvider: b, table: fixture.Table}}
	dir := t.TempDir()
	tasks := execution.New(r, dir)
	s := New(r, tasks, p)
	return r, p, s, tasks, dir, fixture.DiskID
}

func TestEditorOffersIndividualDataFilesystemUnmountInMixedLayout(t *testing.T) {
	r, p, service, _, _, diskID := preparationFixture(t)
	partID := ""
	for i := range r.s.Resources {
		fs := &r.s.Resources[i]
		if fs.Kind != "filesystem" || len(fs.Parents) != 1 {
			continue
		}
		partID = fs.Parents[0]
		fs.Filesystem = "exfat"
		fs.Identity.UUID = "ABCD-1234"
		for j := range r.s.Resources {
			if r.s.Resources[j].ID == partID {
				r.s.Resources[j].Filesystem = "exfat"
				r.s.Resources[j].Details["filesystemUUID"] = "ABCD-1234"
			}
		}
		break
	}
	if partID == "" {
		t.Fatal("fixture has no filesystem")
	}
	whole, err := service.InspectEditor(context.Background(), EditorScope{DiskID: diskID}, true)
	if err != nil || whole.Unmount != nil || len(p.calls) != 0 {
		t.Fatal("mixed layout did not preserve individual preparation", err, p.calls)
	}
	scoped, err := service.InspectEditor(context.Background(), EditorScope{DiskID: diskID, RangeID: partID}, true)
	if err != nil || scoped.Unmount == nil || scoped.Unmount.Plan.Request.Action != "ordinary-filesystem" || len(p.calls) != 0 {
		t.Fatal("scoped data unmount preview unavailable", err, p.calls)
	}
}

func TestEditorPreparationConfirmedChangesStopBeforeFirstEffect(t *testing.T) {
	for _, name := range []string{"uuid", "mount-record", "protected", "application", "unknown-source", "gpt", "expired", "unacknowledged", "forbidden"} {
		t.Run(name, func(t *testing.T) {
			r, p, s, tasks, _, disk := preparationFixture(t)
			status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: disk}, true)
			if err != nil {
				t.Fatal(err)
			}
			plan := status.Unmount.Plan
			var params Parameters
			if err = json.Unmarshal(plan.Request.Parameters, &params); err != nil {
				t.Fatal(err)
			}
			block := params.Operations[0].Resource.ID
			ack, allowed := true, true
			switch name {
			case "uuid":
				for i := range r.s.Resources {
					v := &r.s.Resources[i]
					if v.Kind == "filesystem" && len(v.Parents) == 1 && v.Parents[0] == block {
						v.Identity.UUID = "changed-confirmed-uuid"
					}
				}
			case "mount-record":
				for i := range r.s.Resources {
					v := &r.s.Resources[i]
					if v.Kind == "filesystem" && len(v.Parents) == 1 && v.Parents[0] == block {
						v.Details["mountRecords"] += "changed"
					}
				}
			case "protected":
				for i := range r.s.Resources {
					if r.s.Resources[i].ID == block {
						r.s.Resources[i].Protected = true
					}
				}
			case "application":
				for i := range r.s.Resources {
					if r.s.Resources[i].ID == block {
						r.s.Resources[i].Consumers = append(r.s.Resources[i].Consumers, inventory.Consumer{ID: "app:docker:fixture", Purpose: "Docker"})
					}
				}
			case "unknown-source":
				for i := range r.s.Sources {
					if r.s.Sources[i].ID == "mounts" {
						r.s.Sources[i].ReadState = inventory.Unavailable
					}
				}
			case "gpt":
				p.table.Digest = "changed-confirmed-table"
			case "expired":
				plan, err = tasks.LimitExpiry(plan, time.Now().Add(-time.Second))
				if err != nil {
					t.Fatal(err)
				}
			case "unacknowledged":
				ack = false
			case "forbidden":
				allowed = false
			}
			task, err := s.Apply(context.Background(), plan, "editor-preparation-change-"+name, status.Unmount.Confirmation, ack, allowed)
			if err == nil {
				task = waitPreparation(t, tasks, task)
				if task.State != "failed" {
					t.Fatal("changed plan succeeded", task.State)
				}
			}
			if len(p.calls) != 0 {
				t.Fatal("confirmed source/scope change reached unmount", p.calls)
			}
		})
	}
}

func waitPreparation(t *testing.T, tasks *execution.Manager, task execution.Task) execution.Task {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for task.State == "running" || task.State == "queued" {
		if time.Now().After(deadline) {
			t.Fatal("preparation task did not finish")
		}
		time.Sleep(10 * time.Millisecond)
		var err error
		task, err = tasks.Get(task.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	return task
}

func TestEditorPreparation128CompletesAsOneBoundedNativeJournalTask(t *testing.T) {
	r, p, s, tasks, dir, disk := preparationFixture(t)
	before := r.Snapshot(context.Background(), true)
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: disk}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Apply(context.Background(), status.Unmount.Plan, "editor-128-one-preparation", status.Unmount.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = waitPreparation(t, tasks, task)
	if task.State != "succeeded" {
		t.Fatalf("preparation failed: %+v", task.Steps)
	}
	if len(p.calls) != 128 {
		t.Fatalf("expected 128 actual unmounts, got %d", len(p.calls))
	}
	seen := map[string]bool{}
	for _, call := range p.calls {
		if !strings.HasPrefix(call, "unmount ") || seen[call] {
			t.Fatal("unexpected/repeated effect", call)
		}
		seen[call] = true
	}
	after := r.Snapshot(context.Background(), true)
	for _, old := range before.Resources {
		now, ok := after.Resource(old.ID)
		if !ok || now.Identity != old.Identity {
			t.Fatal("UUID/source disappeared", old.ID)
		}
		if strings.HasPrefix(old.CurrentPath, "/dev/nvme0n1") && len(now.Mounts) > 0 {
			t.Fatal("selected mount remained", now.ID)
		}
	}
	if before.UsageRevision != after.UsageRevision || p.fileData != "retained sentinel" {
		t.Fatal("configuration or file contents changed")
	}
	raw, err := os.ReadFile(filepath.Join(dir, task.ID+".json"))
	if err != nil || len(raw) >= 512*1024 || len(task.Steps) >= 512 {
		t.Fatalf("task envelope exceeds unchanged limits: %d bytes %d records %v", len(raw), len(task.Steps), err)
	}
	oldCalls := len(p.calls)
	again, err := s.Apply(context.Background(), status.Unmount.Plan, "editor-128-one-preparation", status.Unmount.Confirmation, true, true)
	if err != nil || again.ID != task.ID || len(p.calls) != oldCalls {
		t.Fatal("original key replayed", err)
	}
	ready, err := s.InspectEditor(context.Background(), status.Scope, true)
	if err != nil || ready.Ready == nil || ready.Unmount != nil {
		t.Fatal("actual complete unmount did not unlock read-only planning", err)
	}
	t.Logf("one native preparation: %d effects, %d journal records, %d durable bytes", len(p.calls), len(task.Steps), len(raw))
}

func TestEditorPreparationPartialFailureStopsAndOriginalKeyDoesNotReplay(t *testing.T) {
	r, p, s, tasks, _, disk := preparationFixture(t)
	p.failAt = 3
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: disk}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Apply(context.Background(), status.Unmount.Plan, "editor-128-partial-preparation", status.Unmount.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = waitPreparation(t, tasks, task)
	if task.State != "failed" || len(p.calls) != 3 {
		t.Fatalf("partial failure continued: %s %d", task.State, len(p.calls))
	}
	mounted := 0
	for _, v := range r.Snapshot(context.Background(), true).Resources {
		if v.Kind == "filesystem" && len(v.Parents) == 1 && len(v.Mounts) == 1 {
			parent, ok := r.s.Resource(v.Parents[0])
			if ok && len(parent.Parents) == 1 && parent.Parents[0] == disk {
				mounted++
			}
		}
	}
	if mounted != 126 {
		t.Fatalf("partial unmount lost/continued effects: %d mounts remain", mounted)
	}
	again, err := s.Apply(context.Background(), status.Unmount.Plan, "editor-128-partial-preparation", status.Unmount.Confirmation, true, true)
	if err != nil || again.ID != task.ID || again.State != "failed" || len(p.calls) != 3 {
		t.Fatal("failed original task replayed", err)
	}
	if _, err = s.Apply(context.Background(), status.Unmount.Plan, "editor-128-new-key-old-plan", status.Unmount.Confirmation, true, true); err == nil || len(p.calls) != 3 {
		t.Fatal("old confirmed state accepted after partial change", err)
	}
}

func TestEditorPreparationRejectsMixedDuplicateAndWrongScopeBeforeEffects(t *testing.T) {
	_, p, s, tasks, _, disk := preparationFixture(t)
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: disk}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"format", "other-parent", "duplicate", "range", "missing-marker", "over-count", "outer-target", "outer-capability"} {
		t.Run(name, func(t *testing.T) {
			req := status.Unmount.Plan.Request
			var params Parameters
			if err := json.Unmarshal(req.Parameters, &params); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "format":
				params.Operations[0].Kind = "format-ext4"
			case "other-parent":
				params.Operations[0].Parent.ID = "other-disk"
			case "duplicate":
				params.Operations[1] = params.Operations[0]
			case "range":
				params.EditorPreparation.RangeID = params.Operations[0].Resource.ID
			case "missing-marker":
				params.EditorPreparation = nil
			case "over-count":
				params.Operations = append(params.Operations, params.Operations[0])
			case "outer-target":
				req.Targets = []writeguard.Target{{ID: disk, Mode: "erase"}}
			case "outer-capability":
				req.Capabilities = []string{"mount", "ext4-mount", "partition"}
			}
			req.Parameters, _ = json.Marshal(params)
			// Even a test-manager signed envelope cannot turn the preparation
			// marker into erase/mount authority or another disk's operations.
			plan, err := tasks.Preflight(context.Background(), req, true)
			if err == nil {
				_, err = s.Apply(context.Background(), plan, "editor-invalid-preparation-"+name, "", true, true)
			}
			if err == nil || len(p.calls) != 0 {
				t.Fatal("invalid preparation reached a writer", err)
			}
		})
	}
}

func TestEditorPreparation128NativeInventoryFitsOneSignedPlan(t *testing.T) {
	r, p, s, _, _, disk := preparationFixture(t)
	before, _ := json.Marshal(r.s)
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: disk}, true)
	if err != nil {
		t.Fatal("128 mounted editor preparation rejected", err)
	}
	if status.Unmount == nil || status.Ready != nil || len(status.Unmount.Impacts) != 128 {
		t.Fatal("preparation was truncated or bypassed actual unmount")
	}
	body, err := json.Marshal(map[string]any{"plan": status.Unmount.Plan, "idempotencyKey": strings.Repeat("k", 128), "confirmation": status.Unmount.Confirmation, "acknowledged": true})
	if err != nil || len(body) >= 512*1024 {
		t.Fatalf("complete preparation exceeds unchanged HTTP bound: %d %v", len(body), err)
	}
	after, _ := json.Marshal(r.s)
	if string(before) != string(after) || len(p.calls) != 0 {
		t.Fatal("inspection changed mounts, UUID/config facts or called a writer")
	}
	t.Logf("native 128-filesystem preparation apply payload: %d bytes", len(body))
}

func TestEditorPreparationDoesNotRaiseOrdinaryOrGlobalTargetLimits(t *testing.T) {
	r, p, s, _, _, _ := preparationFixture(t)
	drafts := []Draft{}
	for _, v := range r.s.Resources {
		if v.Kind == "filesystem" && len(v.Mounts) == 1 {
			drafts = append(drafts, Draft{Kind: "unmount", ResourceID: v.ID})
			if len(drafts) == 17 {
				break
			}
		}
	}
	if _, err := s.Preflight(context.Background(), drafts, true); err == nil || !strings.Contains(err.Error(), "PLAN_SIZE_INVALID") {
		t.Fatal("ordinary 17-operation contract changed", err)
	}
	req := writeguard.Request{Action: "ordinary-ext4"}
	for i := 0; i < 33; i++ {
		req.Targets = append(req.Targets, writeguard.Target{ID: fmt.Sprint(i), Mode: "unmount"})
	}
	if _, err := writeguard.Evaluate(r.s, req, true); err == nil || !strings.Contains(err.Error(), "INVALID_PLAN") {
		t.Fatal("global target protection widened", err)
	}
	if len(p.calls) != 0 {
		t.Fatal("limit checks wrote")
	}
}

func TestEditorPreparationScopedMountDoesNotCollectNeighbors(t *testing.T) {
	r, p, s, _, _, disk := preparationFixture(t)
	var selected string
	for _, v := range r.s.Resources {
		if v.Kind == "partition" && len(v.Parents) == 1 && v.Parents[0] == disk {
			selected = v.ID
			break
		}
	}
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: disk, RangeID: selected}, true)
	if err != nil || status.Unmount == nil || status.Ready != nil || len(status.Unmount.Impacts) != 1 {
		t.Fatalf("scoped preparation included neighboring mounts: %v", err)
	}
	if len(p.calls) != 0 {
		t.Fatal("scoped inspection wrote")
	}
}
