package attention

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type outcomeTasks struct{ tasks []execution.Task }

func (r *outcomeTasks) List() ([]execution.Task, error) { return r.tasks, nil }
func encoded(v any) json.RawMessage                     { raw, _ := json.Marshal(v); return raw }
func backupFixture(at time.Time, state string) execution.Task {
	resources := []inventory.Resource{}
	for _, id := range []string{"source", "workspace", "repository"} {
		resources = append(resources, inventory.Resource{ID: id, Kind: "filesystem", Identity: inventory.Identity{Key: "uuid:" + id, Reliable: true}})
	}
	return execution.Task{State: state, CreatedAt: at, UpdatedAt: at, Steps: []execution.StepResult{{Name: "backup", State: state}}, Plan: execution.Plan{Request: writeguard.Request{Action: "backup-create", Targets: []writeguard.Target{{ID: "source"}, {ID: "workspace"}, {ID: "repository"}}, Parameters: encoded(map[string]any{"source": map[string]string{"resourceId": "source"}})}, Check: writeguard.Check{Resources: resources}}}
}
func TestAcknowledgedInterruptedBackupCannotReactivateResolvedFailures(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	at := s.now()
	failed := backupFixture(at.Add(-3*time.Hour), "failed")
	succeeded := backupFixture(at.Add(-2*time.Hour), "succeeded")
	f.o.Signals = backupSignals([]execution.Task{failed})
	require(t, s.Sample(ctx))
	f.o.Signals = backupSignals([]execution.Task{failed, succeeded})
	require(t, s.Sample(ctx))
	interrupted := backupFixture(at.Add(-time.Hour), "failed")
	interrupted.UpdatedAt = at
	interrupted.Steps = []execution.StepResult{{Name: "read-only view", State: "succeeded"}, {Name: "backup", State: "unknown"}}
	f.o.Signals = backupSignals([]execution.Task{failed, succeeded, interrupted})
	require(t, s.Sample(ctx))
	require(t, s.Sample(ctx))
	st, _ := s.State()
	for _, event := range st.Events {
		if event.Active || event.Occurrence != 1 {
			t.Fatal("acknowledgement became a new failure", event)
		}
	}
	signals := backupSignals([]execution.Task{failed, succeeded, interrupted})
	if len(signals) != 1 || signals[0].Binding.ID != "source" || signals[0].Active {
		t.Fatal("backup dependencies became failure sources", signals)
	}
}
func retiredTask(action string) execution.Task {
	image := filebacking.Image{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "owned", Path: "/mnt/carrier/images/owned.img", Inode: 42, ParentInode: 2, Created: true}
	result := image
	result.Phase = "deleted"
	if action == "forget" {
		result.Phase = "forgotten"
	}
	return execution.Task{State: "succeeded", Steps: []execution.StepResult{{Name: "operation", State: "succeeded"}, {Name: "verify", State: "succeeded"}}, Plan: execution.Plan{Request: writeguard.Request{Action: "loop-image", Parameters: encoded(map[string]any{"action": action, "image": image})}}, Response: encoded(result)}
}
func TestConfirmedImageRetirementResolvesOnlyItsMissingAlertAndSurvivesReload(t *testing.T) {
	for _, action := range []string{"delete", "forget"} {
		t.Run(action, func(t *testing.T) {
			s, f, _ := setup(t)
			ctx := context.Background()
			image := f.o.Snapshot.Resources[0]
			image.Identity.Key = "file-image:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			f.o.Snapshot.Resources = []inventory.Resource{image}
			require(t, s.Sample(ctx))
			f.o.Snapshot.Resources = nil
			require(t, s.Sample(ctx))
			before, _ := s.State()
			if len(before.Events) != 1 || !before.Events[0].Active {
				t.Fatal(before)
			}
			tasks := &outcomeTasks{tasks: []execution.Task{retiredTask(action)}}
			n := NativeSource{Reader: snapshotReader{f.o.Snapshot}, Tasks: tasks, DockerStatePath: filepath.Join(filepath.Dir(s.store.Path), "docker-absent"), HostStatePath: filepath.Join(filepath.Dir(s.store.Path), "host-absent")}
			s.source = n
			require(t, s.Sample(ctx))
			reloaded := New(n, fixtureLock{}, nil, s.store.Path)
			reloaded.now = s.now
			require(t, reloaded.Sample(ctx))
			st, _ := reloaded.State()
			if len(st.Events) != 1 || st.Events[0].Active || st.Events[0].RecoveredAt == nil || !strings.Contains(st.Events[0].Resolution, "退出管理") {
				t.Fatal("confirmed retirement is still a missing disk", st)
			}
			if st.Events[0].ID != before.Events[0].ID || st.Events[0].Occurrence != 1 || st.Events[0].Message != before.Events[0].Message {
				t.Fatal("original history was replaced", st)
			}
		})
	}
}

func TestRetirementReceiptsRejectFailureUnknownDetachAndIdentityMismatch(t *testing.T) {
	for _, change := range []string{"failed", "interrupted", "unknown-step", "not-run", "detach", "no-response", "wrong-inode", "external-delete"} {
		t.Run(change, func(t *testing.T) {
			task := retiredTask("delete")
			switch change {
			case "failed", "interrupted":
				task.State = change
			case "unknown-step":
				task.Steps[1].State = "unknown"
			case "not-run":
				task.Steps[1].State = "not-run"
			case "detach":
				task.Plan.Request.Parameters = encoded(map[string]any{"action": "detach"})
			case "no-response":
				task.Response = nil
			case "wrong-inode":
				var r filebacking.Image
				json.Unmarshal(task.Response, &r)
				r.Inode++
				task.Response = encoded(r)
			case "external-delete":
				var p struct {
					Action string            `json:"action"`
					Image  filebacking.Image `json:"image"`
				}
				json.Unmarshal(task.Plan.Request.Parameters, &p)
				p.Image.Created = false
				task.Plan.Request.Parameters = encoded(p)
			}
			if len(retiredImages([]execution.Task{task})) != 0 {
				t.Fatal(change, "retired a source without a verified success")
			}
		})
	}
}

func TestRegisteredOrPresentImageAndStaleInventoryKeepMissingHistory(t *testing.T) {
	for _, condition := range []string{"registered", "present", "stale", "unreadable-registry"} {
		t.Run(condition, func(t *testing.T) {
			s, f, _ := setup(t)
			ctx := context.Background()
			r := f.o.Snapshot.Resources[0]
			r.Identity.Key = "file-image:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			f.o.Snapshot.Resources = []inventory.Resource{r}
			require(t, s.Sample(ctx))
			f.o.Snapshot.Resources = nil
			require(t, s.Sample(ctx))
			images := filepath.Join(filepath.Dir(s.store.Path), "images.json")
			if condition == "registered" {
				image := filebacking.Image{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "still wanted", Purpose: "test"}
				_, e := (filebacking.Store{Path: images}).Save(filebacking.State{Version: 1, Images: map[string]filebacking.Image{image.ID: image}}, nil)
				require(t, e)
			}
			if condition == "unreadable-registry" {
				require(t, os.WriteFile(images, []byte("{"), 0600))
			}
			if condition == "present" {
				r.Identity.Reliable = false
				f.o.Snapshot.Resources = []inventory.Resource{r}
			}
			if condition == "stale" {
				f.o.Snapshot.ReadState = inventory.Stale
			}
			s.source = NativeSource{Reader: snapshotReader{f.o.Snapshot}, Tasks: &outcomeTasks{[]execution.Task{retiredTask("delete")}}, FileImagesStatePath: images, DockerStatePath: images + "-docker", HostStatePath: images + "-host"}
			require(t, s.Sample(ctx))
			st, _ := s.State()
			if len(st.Events) != 1 || !st.Events[0].Active {
				t.Fatal(condition, "wrongly resolved", st)
			}
		})
	}
}

func TestBackupProjectionMigrationPreservesRealFailuresAndTaskHistory(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	at := s.now()
	failed := backupFixture(at.Add(-3*time.Hour), "failed")
	good := backupFixture(at.Add(-2*time.Hour), "succeeded")
	ack := backupFixture(at.Add(-time.Hour), "failed")
	ack.UpdatedAt = at
	ack.Steps[0].State = "unknown"
	// Replay the old all-target projection into durable events, then correct it
	// through the actual NativeSource -> Service.Sample boundary.
	for _, r := range failed.Plan.Check.Resources {
		f.o.Signals = append(f.o.Signals, Signal{Binding{r.ID, r.Identity.Key}, "backup-failed", true, true, "old projection"})
	}
	real := Binding{"unrelated", "uuid:unrelated"}
	f.o.Signals = append(f.o.Signals, Signal{real, "backup-failed", true, true, "real existing failure"})
	require(t, s.Sample(ctx))
	tasks := &outcomeTasks{[]execution.Task{failed, good, ack}}
	before := encoded(tasks.tasks)
	n := NativeSource{Reader: snapshotReader{f.o.Snapshot}, Tasks: tasks, FileImagesStatePath: filepath.Join(filepath.Dir(s.store.Path), "images-absent")}
	s.source = n
	require(t, s.Sample(ctx))
	require(t, s.Sample(ctx))
	st, _ := s.State()
	active := 0
	for _, e := range st.Events {
		if e.Active {
			active++
			if e.Binding != real {
				t.Fatal("stale backup projection survived", e)
			}
		}
	}
	if active != 1 || len(st.Events) != 4 || string(before) != string(encoded(tasks.tasks)) {
		t.Fatal("history lost or real failure cleared", st)
	}
	// A genuinely new failed execution must reactivate only the real source.
	later := backupFixture(at.Add(time.Hour), "failed")
	tasks.tasks = append(tasks.tasks, later)
	require(t, s.Sample(ctx))
	st, _ = s.State()
	for _, e := range st.Events {
		if e.Binding.ID == "source" && (!e.Active || e.Occurrence != 2 || e.Resolution != "") {
			t.Fatal("new failure was suppressed", e)
		}
	}
}

func TestUnknownOrMalformedBackupScopeCannotCorrectOtherConditions(t *testing.T) {
	first := backupFixture(time.Now(), "failed")
	unknown := backupFixture(first.UpdatedAt.Add(time.Hour), "interrupted")
	unknown.Plan.Request.Parameters = encoded(map[string]any{"source": map[string]string{"resourceId": "workspace"}})
	_, corrections := backupOutcomes([]execution.Task{first, unknown})
	for _, b := range corrections {
		if b.ID == "workspace" {
			t.Fatal("unknown real source treated as dependency")
		}
	}
	unknown.Plan.Request.Parameters = []byte(`{"source":`)
	_, corrections = backupOutcomes([]execution.Task{first, unknown})
	if len(corrections) != 0 {
		t.Fatal("malformed scope proved recovery")
	}
	queued := first
	queued.State = "failed"
	queued.Steps = []execution.StepResult{{Name: "backup", State: "not-run"}}
	if definiteBackup(queued) {
		t.Fatal("acknowledged but unexecuted backup became failure")
	}
	restore := first
	restore.Plan.Request.Action = "backup-restore"
	restore.Plan.Request.Parameters = encoded(map[string]any{"destination": map[string]string{"resourceId": "repository"}})
	values, _ := backupOutcomes([]execution.Task{restore})
	if len(values) != 1 || values[0].Binding.ID != "repository" {
		t.Fatal("restore was attributed to its read workspace", values)
	}
}

func TestCapturedVMHistoryIsCorrectedWithoutLosingRealAlerts(t *testing.T) {
	raw, e := os.ReadFile("../../../../docs/archive/evidence/storage-alert-followup/native-before.json")
	require(t, e)
	var input struct {
		Snapshot          inventory.Snapshot `json:"snapshot"`
		Tasks             []execution.Task   `json:"tasks"`
		Events            []Event            `json:"events"`
		Expected          []Binding          `json:"expected"`
		OriginalActiveIDs []string           `json:"originalActiveIDs"`
	}
	require(t, json.Unmarshal(raw, &input))
	s, _, _ := setup(t)
	ctx := context.Background()
	require(t, s.update(ctx, func(d *document) error { d.Events = input.Events; d.Expected = input.Expected; return nil }))
	tasks := &outcomeTasks{input.Tasks}
	originalTasks := encoded(tasks.tasks)
	source := NativeSource{Reader: snapshotReader{input.Snapshot}, Tasks: tasks, FileImagesStatePath: filepath.Join(filepath.Dir(s.store.Path), "images-absent"), DockerStatePath: filepath.Join(filepath.Dir(s.store.Path), "docker-absent"), HostStatePath: filepath.Join(filepath.Dir(s.store.Path), "host-absent")}
	s.source = source
	for i := 0; i < 3; i++ {
		require(t, s.Sample(ctx))
	}
	reloaded := New(source, fixtureLock{}, nil, s.store.Path)
	reloaded.now = s.now
	require(t, reloaded.Sample(ctx))
	state, e := reloaded.State()
	require(t, e)
	active := map[string]bool{}
	for _, event := range state.Events {
		if event.Active {
			active[event.ID] = true
		}
		for _, old := range input.Events {
			if event.ID == old.ID && (event.Occurrence != old.Occurrence || event.FirstAt != old.FirstAt || event.Message != old.Message) {
				t.Fatal("historical issue was rewritten", event.ID)
			}
		}
	}
	if len(active) != len(input.OriginalActiveIDs) {
		t.Fatal("wrong active set after native replay", active)
	}
	for _, id := range input.OriginalActiveIDs {
		if !active[id] {
			t.Fatal("original real alert was cleared", id)
		}
	}
	if len(state.Events) != len(input.Events) || string(originalTasks) != string(encoded(tasks.tasks)) {
		t.Fatal("event/task history mutated")
	}
}
