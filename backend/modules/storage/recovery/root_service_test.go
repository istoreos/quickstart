package recovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type rootWorkflowProvider struct {
	statusOwner
	calls atomic.Int32
}

func TestRootInterruptionCanOnlyObserveItsOriginalSignedCreate(t *testing.T) {
	for _, change := range []string{"valid", "generic", "other-task", "other-boot", "other-volume", "other-target", "extra-target", "wrong-mode", "wrong-action"} {
		t.Run(change, func(t *testing.T) {
			record := rootPointFixture()
			p := pointParameters{RootTaskID: record.Root.TaskID, RootBootID: record.FreezeBootID, Draft: Draft{Owner: "system", SourceID: record.Volume.ID, Action: "create"}, Source: Source{Owner: "system", Kind: "root_overlay", ID: record.Volume.ID, ResourceID: "lv:" + record.Volume.UUID}}
			targets := []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}
			action := "recovery-create"
			switch change {
			case "generic":
				p.RootTaskID = ""
				p.Source.Kind = "system_ext4"
			case "other-task":
				p.RootTaskID = strings.Repeat("f", 64)
			case "other-boot":
				p.RootBootID = "other"
			case "other-volume":
				p.Source.ID = "other"
			case "other-target":
				targets[0].ID = "foreign"
			case "extra-target":
				targets = append(targets, targets[0])
			case "wrong-mode":
				targets[0].Mode = "erase"
			case "wrong-action":
				action = "recovery-restore"
			}
			raw, _ := json.Marshal(p)
			task := execution.Task{Plan: execution.Plan{Request: writeguard.Request{Action: action, Targets: targets, Parameters: raw}}}
			if rootPointTaskMatches(task, record) != (change == "valid") {
				t.Fatal(change)
			}
		})
	}
}

func TestRootClientMustPreserveSignedPlanJSONRepresentation(t *testing.T) {
	s, provider, _, tasks := rootWorkflowFixture(t)
	preview, err := s.Preview(context.Background(), Draft{Owner: "system", SourceID: "root", Action: "create"}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(preview.Plan)
	if err != nil {
		t.Fatal(err)
	}
	encoded := bytes.ReplaceAll(raw, []byte("系统改动恢复点"), []byte(`\u7cfb\u7edf\u6539\u52a8\u6062\u590d\u70b9`))
	var altered execution.Plan
	if err = json.Unmarshal(encoded, &altered); err != nil {
		t.Fatal(err)
	}
	if err = tasks.Validate(context.Background(), altered, true); err == nil || !strings.Contains(err.Error(), "INVALID_CONFIRMATION") {
		t.Fatal("fixture did not reproduce escaped-JSON signature refusal", err)
	}
	if err = tasks.Validate(context.Background(), preview.Plan, true); err != nil || provider.calls.Load() != 0 {
		t.Fatal("original plan validation wrote or failed", provider.calls.Load(), err)
	}
}

func (p *rootWorkflowProvider) ExecutePoint(ctx context.Context, session, key string, source Source, d Draft, accepted func(string) error) (any, error) {
	if !lease.Held(ctx) || !strings.HasPrefix(key, "qs-point-") {
		return nil, errors.New("missing original workflow lease/key")
	}
	p.calls.Add(1)
	if err := accepted(strings.Repeat("c", 32)); err != nil {
		return nil, err
	}
	return map[string]any{"point": Point{ID: strings.Repeat("c", 32), Owner: "system", SourceID: source.ID, Name: d.Name, Scope: "root_overlay", State: "available", Consistency: "filesystem"}}, nil
}

type rootWorkflowReader struct{ snapshot inventory.Snapshot }

func (r rootWorkflowReader) Snapshot(context.Context, bool) inventory.Snapshot { return r.snapshot }

func rootWorkflowFixture(t *testing.T) (*Service, *rootWorkflowProvider, *ownership.SandboxRoot, *execution.Manager) {
	t.Helper()
	root := &ownership.SandboxRoot{TaskID: strings.Repeat("b", 64), ObservedBootID: "11111111-1111-4111-8111-111111111111", Volume: ownership.Volume{ID: "root", UUID: "root-uuid"}}
	provider := &rootWorkflowProvider{statusOwner: statusOwner{sources: []Source{{Owner: "system", ID: "root", ResourceID: "lv:root-uuid", Kind: "root_overlay", Name: "系统沙箱"}}, points: []Point{}}}
	reader := rootWorkflowReader{snapshot: inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{{ID: "lv:root-uuid", Kind: "lv", Owner: "system", Protected: true, ReadState: inventory.Fresh, Revision: "root-r1", Identity: inventory.Identity{Key: "lv:root-uuid", Reliable: true}}}, Capabilities: []inventory.Capability{{Feature: "lvm", State: "ready"}, {Feature: "thin", State: "ready"}}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		reader.snapshot.Sources = append(reader.snapshot.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	dir, err := os.MkdirTemp("/dev/shm", "qs-root-workflow-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	tasks := execution.New(reader, filepath.Join(dir, "tasks"))
	s := New(reader, tasks, provider)
	s.rootOwner = func() (ownership.SandboxRoot, error) { return *root, nil }
	return s, provider, root, tasks
}

func waitRootWorkflowTask(t *testing.T, tasks *execution.Manager, id string) execution.Task {
	t.Helper()
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		task, err := tasks.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("root workflow did not finish")
	return execution.Task{}
}

func TestRootSignedWorkflowKeepsOptionalNameScopeAndIdempotency(t *testing.T) {
	s, provider, root, tasks := rootWorkflowFixture(t)
	draft := Draft{Owner: "system", SourceID: "root", Action: "create"}
	preview, err := s.Preview(context.Background(), draft, true, "")
	if err != nil {
		t.Fatal(err)
	}
	var parameters pointParameters
	if json.Unmarshal(preview.Plan.Request.Parameters, &parameters) != nil || parameters.Draft.Name != "系统改动恢复点" || parameters.RootTaskID != root.TaskID || parameters.RootBootID != root.ObservedBootID || strings.Contains(preview.Impact, "停止") {
		t.Fatal(parameters, preview.Impact)
	}
	task, err := s.Apply(context.Background(), preview.Plan, "root-create-original-key", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	finished := waitRootWorkflowTask(t, tasks, task.ID)
	if finished.State != "succeeded" {
		t.Fatal(finished.Error)
	}
	duplicate, err := s.Apply(context.Background(), preview.Plan, "root-create-original-key", preview.Confirmation, true, true, "")
	if err != nil || duplicate.ID != task.ID || provider.calls.Load() != 1 {
		t.Fatal(duplicate, provider.calls.Load(), err)
	}
	if _, err = New(s.reader, tasks, provider).Apply(context.Background(), preview.Plan, "root-cross-owner-key", preview.Confirmation, true, true, ""); err == nil {
		t.Fatal("generic endpoint accepted root plan")
	}
}

func TestRootWorkflowRefusesChangedBootBeforeProviderWrites(t *testing.T) {
	s, provider, root, tasks := rootWorkflowFixture(t)
	preview, err := s.Preview(context.Background(), Draft{Owner: "system", SourceID: "root", Action: "create", Name: "before reboot"}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	root.ObservedBootID = "22222222-2222-4222-8222-222222222222"
	task, err := s.Apply(context.Background(), preview.Plan, "root-old-boot-key", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	finished := waitRootWorkflowTask(t, tasks, task.ID)
	ownerChanged := false
	for _, step := range finished.Steps {
		ownerChanged = ownerChanged || strings.Contains(step.Error, "RECOVERY_OWNER_CHANGED")
	}
	if finished.State != "failed" || !ownerChanged || provider.calls.Load() != 0 {
		t.Fatal(finished.Error, finished.Steps, provider.calls.Load())
	}
}

func TestRootPlanCannotBecomeGenericEXT4IncusOrUnverifiedMaintenance(t *testing.T) {
	for _, change := range []string{"ordinary source", "incus owner", "other resource", "other volume", "delete", "restore", "clone", "name too long"} {
		t.Run(change, func(t *testing.T) {
			s, provider, _, _ := rootWorkflowFixture(t)
			d := Draft{Owner: "system", SourceID: "root", Action: "create", Name: "point"}
			switch change {
			case "ordinary source":
				provider.sources[0].Kind = "system_ext4"
			case "incus owner":
				d.Owner = "lighthost"
			case "other resource":
				provider.sources[0].ResourceID = "lv:foreign"
			case "other volume":
				d.SourceID = "foreign"
			case "name too long":
				d.Name = strings.Repeat("名", 49)
			default:
				d.Action = change
				d.PointID = "point"
			}
			if _, err := s.compile(context.Background(), "", d); err == nil || provider.calls.Load() != 0 {
				t.Fatal(change, err)
			}
		})
	}
	s, provider, _, _ := rootWorkflowFixture(t)
	if _, err := New(s.reader, s.tasks, provider).compile(context.Background(), "", Draft{Owner: "system", SourceID: "root", Action: "create", Name: "point"}); err == nil {
		t.Fatal("generic recovery adopted root source")
	}
}

func TestRootReconcileWithoutPendingIntentDoesNotProbeOrCreate(t *testing.T) {
	dir, err := os.MkdirTemp("/dev/shm", "qs-root-reconcile-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	reader := &countedReader{}
	s := NewRootService(reader, nil, freeze.Native{})
	s.owner.Path = filepath.Join(dir, "points.json")
	if err = s.Reconcile(context.Background()); err != nil || reader.calls != 0 {
		t.Fatal(reader.calls, err)
	}
	if _, err = os.Stat(s.owner.Path); !os.IsNotExist(err) {
		t.Fatal("empty startup wrote point store", err)
	}
}
