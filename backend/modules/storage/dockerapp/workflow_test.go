package dockerapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type testReader struct {
	mu sync.Mutex
	s  inventory.Snapshot
}

func TestSwitchTaskDoesNotReportSkippedCopyAsCompleted(t *testing.T) {
	steps := (&Service{}).steps(Parameters{Kind: "migrate", Mode: "switch"})
	if len(steps) != 7 {
		t.Fatalf("switch must expose only the seven executed phases, got %d", len(steps))
	}
	for _, step := range steps {
		if strings.Contains(step.Name, "复制Docker数据") || strings.Contains(step.Name, "校验内容") {
			t.Fatalf("a path-only switch cannot report copy work: %s", step.Name)
		}
	}
}

func (r *testReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.s
}
func textPointer(s string) *string { return &s }
func fixture() inventory.Snapshot {
	s := inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{}, Sources: []inventory.Source{}, Capabilities: []inventory.Capability{}}
	for _, name := range []string{"blocks", "mounts", "swap", "applications"} {
		s.Sources = append(s.Sources, inventory.Source{ID: name, ReadState: inventory.Fresh})
	}
	for _, name := range []string{"old", "new"} {
		disk := inventory.Resource{ID: name, Kind: "disk", Identity: inventory.Identity{Key: "serial:" + name, Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Capacity: inventory.Capacity{BlockBytes: textPointer("1073741824")}, Details: map[string]string{}, Mounts: []string{}, Consumers: []inventory.Consumer{}}
		fs := inventory.Resource{ID: "fs:" + name, Kind: "filesystem", Identity: inventory.Identity{Key: "fs:" + name, UUID: name, Reliable: true}, Parents: []string{name}, Filesystem: "ext4", ReadState: inventory.Fresh, Revision: "one", Capacity: inventory.Capacity{FilesystemBytes: textPointer("1073741824")}, Mounts: []string{"/mnt/" + name}, Details: map[string]string{}, Consumers: []inventory.Consumer{}}
		if name == "old" {
			disk.Protected = true
			fs.Protected = true
		}
		s.Resources = append(s.Resources, disk, fs)
	}
	return s
}

type testProvider struct {
	mu             sync.Mutex
	runtime        Runtime
	calls          []string
	fail           string
	free           string
	empty          bool
	targetIDs      []string
	unrelated      bool
	externalAfter  string
	sourceStoreErr error
	targetStoreErr error
}

func (p *testProvider) VerifyStorage(_ context.Context, _ Binding, _ string, target bool) error {
	if target {
		return p.targetStoreErr
	}
	return p.sourceStoreErr
}

func (p *testProvider) Prerequisites(context.Context) error     { return nil }
func (p *testProvider) CopyPrerequisites(context.Context) error { return nil }
func (p *testProvider) InspectStatus(ctx context.Context) (Runtime, error) {
	runtime, err := p.Inspect(ctx)
	runtime.Bytes, runtime.BytesKnown = 0, false
	return runtime, err
}
func (p *testProvider) InspectTarget(context.Context, Binding, Runtime) (TargetState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return TargetState{Exists: true, Empty: p.empty, DockerData: !p.empty && !p.unrelated, ContainerIDs: append([]string(nil), p.targetIDs...)}, nil
}
func (p *testProvider) PrepareExisting(_ context.Context, v Parameters) (Binding, error) {
	return v.Target, p.step("prepare-existing")
}
func (p *testProvider) StageTarget(context.Context, Parameters) error {
	if err := p.step("stage"); err != nil {
		return err
	}
	p.mu.Lock()
	p.empty = true
	p.mu.Unlock()
	return nil
}
func (p *testProvider) Inspect(context.Context) (Runtime, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail == "inspect" && p.runtime.Path == "/mnt/new/docker" {
		return Runtime{}, errors.New("injected inspect")
	}
	if !p.runtime.Running {
		unknown := p.runtime
		unknown.Driver = ""
		unknown.Containers = 0
		unknown.ContainerIDs = nil
		return unknown, nil
	}
	return p.runtime, nil
}
func (p *testProvider) Directory(_ context.Context, path string) (string, string, uint64, error) {
	if path == "/mnt/old/docker" {
		return "/mnt/old", "/", 100, nil
	}
	return "/mnt/new", "/", 200, nil
}
func (p *testProvider) Check(_ context.Context, _ Binding, empty bool) (*string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if empty && !p.empty {
		return nil, errors.New("not empty")
	}
	return textPointer(p.free), nil
}
func (p *testProvider) step(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, name)
	if p.externalAfter == name {
		p.runtime.ConfigDigest = "external-during-" + name
	}
	if name == p.fail {
		return fmt.Errorf("injected %s", name)
	}
	return nil
}
func (p *testProvider) Prepare(_ context.Context, v Parameters) (Binding, error) {
	return v.Target, p.step("prepare")
}
func (p *testProvider) Stop(context.Context) error {
	if err := p.step("stop"); err != nil {
		return err
	}
	p.mu.Lock()
	p.runtime.Running = false
	p.mu.Unlock()
	return nil
}
func (p *testProvider) Copy(context.Context, Parameters) error   { return p.step("copy") }
func (p *testProvider) Verify(context.Context, Parameters) error { return p.step("verify") }
func (p *testProvider) Switch(_ context.Context, v Parameters) (string, error) {
	if err := p.step("switch"); err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.runtime.Path = v.Target.Path
	if p.runtime.ContainerdSnapshotter {
		p.runtime.ContainerdRoot = filepath.Join(v.Target.Path, "containerd", "daemon")
	}
	p.runtime.ConfigDigest = "new-config"
	p.empty = false
	written := "new-config"
	if p.externalAfter == "switch" {
		p.runtime.ConfigDigest = "external-after-switch"
	}
	return written, nil
}
func (p *testProvider) Start(context.Context, Binding) error {
	if err := p.step("start"); err != nil {
		return err
	}
	p.mu.Lock()
	p.runtime.Running = true
	if p.runtime.Path == "/mnt/new/docker" && p.targetIDs != nil {
		p.runtime.ContainerIDs = append([]string(nil), p.targetIDs...)
		p.runtime.Containers = len(p.targetIDs)
	}
	p.mu.Unlock()
	return nil
}
func setup(t *testing.T) (*Service, *execution.Manager, *testReader, *testProvider) {
	t.Helper()
	t.Setenv("TMPDIR", "/tmp")
	r := &testReader{s: fixture()}
	p := &testProvider{runtime: Runtime{Path: "/mnt/old/docker", ConfigDigest: "old-config", Running: true, Driver: "overlay2", Bytes: 1024, Containers: 1, ContainerIDs: []string{"container-one"}, WorkloadKnown: true}, free: "536870912", empty: true}
	dir, err := os.MkdirTemp("/tmp", "quickstart-docker-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	manager := execution.New(r, filepath.Join(dir, "tasks"))
	return New(r, manager, p, Store{Path: filepath.Join(dir, "state", "docker.json")}), manager, r, p
}
func wait(t *testing.T, m *execution.Manager, id string) execution.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, err := m.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "running" && task.State != "queued" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task timeout")
	return execution.Task{}
}
func plan(t *testing.T, s *Service) Preview {
	t.Helper()
	v, e := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true)
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func TestContainerdSnapshotterMigrationPreflight(t *testing.T) {
	for _, tc := range []struct {
		name, root, wantError string
		snapshotter           bool
	}{
		{name: "managed containerd under data root", root: "/mnt/old/docker/containerd/daemon", snapshotter: true},
		{name: "containerd outside data root", root: "/var/lib/containerd", snapshotter: true, wantError: "DOCKER_CONTAINERD_ROOT_UNSUPPORTED"},
		{name: "snapshotter identity missing", root: "/mnt/old/docker/containerd/daemon", wantError: "DOCKER_RUNTIME_UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, p := setup(t)
			p.runtime.Driver = "overlayfs"
			p.runtime.ContainerdRoot = tc.root
			p.runtime.ContainerdSnapshotter = tc.snapshotter
			status := s.Status(context.Background())
			if status.CanPlan != (tc.wantError == "") {
				t.Fatalf("status canPlan=%t, reason=%q", status.CanPlan, status.Reason)
			}
			_, err := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true)
			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("managed overlayfs runtime rejected: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("want %s, got %v", tc.wantError, err)
			}
		})
	}
}

func TestSwitchEmptyTargetRequiresKnownSourceStateAndRechecksBeforeStop(t *testing.T) {
	s, m, _, p := setup(t)
	p.runtime.ContainerIDs = nil
	p.runtime.Containers = 0
	p.runtime.WorkloadKnown = false
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", Mode: "switch", ResourceID: "fs:new"}, true); err == nil || !strings.Contains(err.Error(), "DOCKER_WORKLOAD_UNKNOWN") {
		t.Fatalf("unknown source admitted for fresh start: %v", err)
	}
	p.runtime.WorkloadKnown = true
	p.runtime.WorkloadEmpty = true
	v, err := s.Preflight(context.Background(), Draft{Kind: "migrate", Mode: "switch", ResourceID: "fs:new"}, true)
	if err != nil {
		t.Fatal(err)
	}
	p.runtime.WorkloadEmpty = false
	job, err := s.Apply(context.Background(), v.Plan, "switch-workload-race", v.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = wait(t, m, job.ID)
	if job.State == "succeeded" || !strings.Contains(job.Steps[0].Error, "DOCKER_SOURCE_CHANGED") {
		t.Fatalf("source added Docker data but switch proceeded: state=%s firstError=%q", job.State, job.Steps[0].Error)
	}
	for _, call := range p.calls {
		if call == "stop" || call == "switch" {
			t.Fatalf("Docker changed after source gained data: %v", p.calls)
		}
	}
}

func TestContainerdSnapshotterMigrationVerifiesNewRoot(t *testing.T) {
	s, m, _, p := setup(t)
	p.runtime.Driver = "overlayfs"
	p.runtime.ContainerdSnapshotter = true
	p.runtime.ContainerdRoot = "/mnt/old/docker/containerd/daemon"
	v := plan(t, s)
	job, err := s.Apply(context.Background(), v.Plan, "containerd-overlayfs-migration", v.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if job = wait(t, m, job.ID); job.State != "succeeded" {
		t.Fatalf("migration failed: %+v", job)
	}
	if p.runtime.ContainerdRoot != "/mnt/new/docker/containerd/daemon" {
		t.Fatalf("containerd root did not move with data-root: %+v", p.runtime)
	}
}

func TestMigrationRequiresManagedStoresOnSourceAndTargetFilesystem(t *testing.T) {
	s, _, _, p := setup(t)
	p.sourceStoreErr = errors.New("DOCKER_STORE_OUTSIDE_DATA_ROOT")
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); err == nil || !strings.Contains(err.Error(), "DOCKER_STORE_OUTSIDE_DATA_ROOT") {
		t.Fatalf("source store on another filesystem admitted: %v", err)
	}
	p.sourceStoreErr = nil
	p.targetStoreErr = errors.New("DOCKER_STORE_OUTSIDE_DATA_ROOT")
	v := plan(t, s)
	job, err := s.Apply(context.Background(), v.Plan, "store-location-verification", v.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = wait(t, s.tasks, job.ID)
	if job.State == "succeeded" || len(job.Steps) == 0 || !strings.Contains(job.Steps[len(job.Steps)-1].Error, "DOCKER_STORE_OUTSIDE_DATA_ROOT") {
		t.Fatalf("post-start store outside destination reported %s: %v", job.State, job.Error)
	}
}

func TestActiveHandoffStopsReportingReadyWhenStoreMovesOffDestination(t *testing.T) {
	s, m, _, p := setup(t)
	v := plan(t, s)
	job, err := s.Apply(context.Background(), v.Plan, "active-store-location", v.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if job = wait(t, m, job.ID); job.State != "succeeded" {
		t.Fatalf("initial migration failed: %s", job.Error)
	}
	if status := s.Status(context.Background()); !status.Ready {
		t.Fatalf("completed migration not ready: %s", status.Reason)
	}
	p.targetStoreErr = errors.New("DOCKER_STORE_OUTSIDE_DATA_ROOT")
	if status := s.Status(context.Background()); status.Ready || !strings.Contains(status.Reason, "DOCKER_STORE_OUTSIDE_DATA_ROOT") {
		t.Fatalf("store drift still reported ready: ready=%t reason=%q", status.Ready, status.Reason)
	}
}
func TestMigrationAndEveryFailedStageContinueWithoutReplayingSwitchOrCopy(t *testing.T) {
	for _, fail := range []string{"", "prepare", "stop", "copy", "verify", "switch", "start", "inspect"} {
		t.Run("failure-"+fail, func(t *testing.T) {
			s, m, _, p := setup(t)
			v := plan(t, s)
			p.fail = fail
			job, e := s.Apply(context.Background(), v.Plan, "migration-first-key", v.Confirmation, true, true)
			if e != nil {
				t.Fatal(e)
			}
			job = wait(t, m, job.ID)
			if fail == "" {
				if job.State != "succeeded" {
					t.Fatalf("%+v", job)
				}
				state, _, e := s.store.Load()
				if e != nil || state.Phase != "active" {
					t.Fatalf("%+v %v", state, e)
				}
				repeat, e := s.Apply(context.Background(), v.Plan, "migration-first-key", v.Confirmation, true, true)
				if e != nil || repeat.ID != job.ID {
					t.Fatal(repeat, e)
				}
				return
			}
			if job.State == "succeeded" {
				t.Fatal("injected failure reported success")
			}
			state, _, e := s.store.Load()
			if e != nil {
				t.Fatal(e)
			}
			if state.Phase == "active" {
				t.Fatal("failed handoff marked active")
			}
			p.mu.Lock()
			p.fail = ""
			callsBefore := append([]string(nil), p.calls...)
			p.mu.Unlock()
			if job.State == "interrupted" {
				if _, e = m.Reconcile(context.Background(), job.ID, true, true); e != nil {
					t.Fatal(e)
				}
			}
			resume, e := s.Preflight(context.Background(), Draft{Kind: "resume"}, true)
			if e != nil {
				t.Fatal(e)
			}
			next, e := s.Apply(context.Background(), resume.Plan, "migration-resume-key", resume.Confirmation, true, true)
			if e != nil {
				t.Fatal(e)
			}
			next = wait(t, m, next.ID)
			if next.State != "succeeded" {
				t.Fatalf("%+v", next)
			}
			if fail == "switch" || fail == "start" || fail == "inspect" {
				for _, call := range p.calls[len(callsBefore):] {
					if call == "copy" || call == "verify" {
						t.Fatalf("post-switch copied old data again: %v", p.calls)
					}
				}
			}
		})
	}
}

func TestSwitchOnlyUsesTargetContainerListAndNeverCopies(t *testing.T) {
	for _, existing := range []bool{false, true} {
		s, m, _, p := setup(t)
		p.empty = !existing
		p.targetIDs = []string{}
		if existing {
			p.targetIDs = []string{"target-container"}
		}
		v, err := s.Preflight(context.Background(), Draft{Kind: "migrate", Mode: "switch", ResourceID: "fs:new"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if v.Mode != "switch" || v.BackupPath != "" {
			t.Fatalf("wrong plan: %+v", v)
		}
		job, err := s.Apply(context.Background(), v.Plan, "switch-key", v.Confirmation, true, true)
		if err != nil {
			t.Fatal(err)
		}
		job = wait(t, m, job.ID)
		if job.State != "succeeded" {
			t.Fatalf("%+v", job)
		}
		for _, call := range p.calls {
			if call == "copy" || call == "verify" || call == "stage" {
				t.Fatalf("switch wrote data: %v", p.calls)
			}
		}
	}
}

func TestReplaceRetainsTargetAndResumesAfterStagingFailure(t *testing.T) {
	s, m, _, p := setup(t)
	p.empty = false
	v, err := s.Preflight(context.Background(), Draft{Kind: "migrate", Mode: "replace", ResourceID: "fs:new"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.Mode != "replace" || !validBackupPath(v.Target.Path, v.BackupPath) {
		t.Fatalf("wrong backup plan: %+v", v)
	}
	p.fail = "stage"
	job, err := s.Apply(context.Background(), v.Plan, "replace-key", v.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = wait(t, m, job.ID)
	if job.State == "succeeded" {
		t.Fatal("failed stage reported success")
	}
	state, _, err := s.store.Load()
	if err != nil || state.Phase != "staging" {
		t.Fatalf("%+v %v", state, err)
	}
	p.fail = ""
	resume, err := s.Preflight(context.Background(), Draft{Kind: "resume"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if resume.BackupPath != v.BackupPath {
		t.Fatal("resume changed backup destination")
	}
	job, err = s.Apply(context.Background(), resume.Plan, "replace-resume-key", resume.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = wait(t, m, job.ID)
	if job.State != "succeeded" {
		t.Fatalf("%+v", job)
	}
	if !slices.Contains(p.calls, "stage") || !slices.Contains(p.calls, "copy") {
		t.Fatalf("incomplete replace: %v", p.calls)
	}
}

func TestSwitchRejectsUnrelatedTargetContents(t *testing.T) {
	s, _, _, p := setup(t)
	p.empty, p.unrelated = false, true
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", Mode: "switch", ResourceID: "fs:new"}, true); err == nil || !strings.Contains(err.Error(), "DOCKER_TARGET_NOT_DOCKER") {
		t.Fatal(err)
	}
}
func TestMigrationRejectsChangedSpaceIdentityPermissionAndConfirmationWithoutStopping(t *testing.T) {
	for _, change := range []string{"space", "identity", "permission", "confirmation"} {
		t.Run(change, func(t *testing.T) {
			s, m, r, p := setup(t)
			v := plan(t, s)
			allowed := true
			confirm := v.Confirmation
			switch change {
			case "space":
				p.free = "1"
			case "identity":
				r.s.Resources[2].Revision = "replacement"
			case "permission":
				allowed = false
			case "confirmation":
				confirm = "wrong"
			}
			job, e := s.Apply(context.Background(), v.Plan, "migration-denied-key", confirm, true, allowed)
			if e == nil {
				job = wait(t, m, job.ID)
				if job.State == "succeeded" {
					t.Fatal("unsafe success")
				}
			}
			if len(p.calls) > 0 {
				t.Fatalf("provider writes happened: %v", p.calls)
			}
			_, raw, e := s.store.Load()
			if e != nil || len(raw) > 0 {
				t.Fatal("unexpected registration", e)
			}
		})
	}
}
func TestDockerProofRejectsWrongOwnerPurposeReadonlyAndDuplicateUUID(t *testing.T) {
	for _, change := range []string{"incus", "system", "readonly", "duplicate", "foreign-lv"} {
		t.Run(change, func(t *testing.T) {
			s, _, r, _ := setup(t)
			switch change {
			case "incus":
				r.s.Resources[2].Owner = "incus"
			case "system":
				r.s.Resources[2].Protected = true
			case "readonly":
				r.s.Resources[3].ReadOnly = true
			case "duplicate":
				other := r.s.Resources[3]
				other.ID = "duplicate"
				r.s.Resources = append(r.s.Resources, other)
			case "foreign-lv":
				r.s.Resources[2].Kind = "lv"
			}
			_, e := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true)
			if e == nil {
				t.Fatal("unsafe preflight")
			}
		})
	}
}
func TestIncompleteRegistrationGivesStageSpecificRecovery(t *testing.T) {
	s, m, _, p := setup(t)
	v := plan(t, s)
	p.fail = "start"
	job, e := s.Apply(context.Background(), v.Plan, "migration-status-key", v.Confirmation, true, true)
	if e != nil {
		t.Fatal(e)
	}
	wait(t, m, job.ID)
	status := s.Status(context.Background())
	if status.Ready || status.Handoff == nil || !strings.Contains(status.Recovery, "不再从旧目录复制") {
		t.Fatalf("%+v", status)
	}
}

func TestNewMigrationRejectsUnknownStoppedRuntimeButInterruptedCopyCanResume(t *testing.T) {
	s, m, _, p := setup(t)
	p.runtime.Running = false
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); err == nil || !strings.Contains(err.Error(), "DOCKER_RUNTIME_UNKNOWN") {
		t.Fatal("stopped daemon treated as an empty supported engine", err)
	}
	p.runtime.Running = true
	v := plan(t, s)
	p.fail = "copy"
	job, err := s.Apply(context.Background(), v.Plan, "stopped-copy-recovery", v.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, m, job.ID)
	p.mu.Lock()
	p.fail = ""
	p.runtime.Running = false
	p.mu.Unlock()
	resume, err := s.Preflight(context.Background(), Draft{Kind: "resume"}, true)
	if err != nil {
		t.Fatal(err)
	}
	job, err = s.Apply(context.Background(), resume.Plan, "stopped-copy-continue", resume.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	job = wait(t, m, job.ID)
	if job.State != "succeeded" {
		t.Fatalf("known original container set was lost: %+v", job)
	}
}

func (p *testProvider) Configuration(context.Context) (Runtime, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return Runtime{Path: p.runtime.Path, ConfigDigest: p.runtime.ConfigDigest}, nil
}
func TestExternalConfigurationInvalidatesInterruptedMigration(t *testing.T) {
	for _, phase := range []string{"copy", "start"} {
		t.Run(phase, func(t *testing.T) {
			s, m, _, p := setup(t)
			v := plan(t, s)
			p.fail = phase
			task, e := s.Apply(context.Background(), v.Plan, "external-config-original", v.Confirmation, true, true)
			if e != nil {
				t.Fatal(e)
			}
			wait(t, m, task.ID)
			_, before, e := s.store.Load()
			if e != nil {
				t.Fatal(e)
			}
			p.mu.Lock()
			p.fail = ""
			p.runtime.Path = "/mnt/mise-runtime/docker"
			p.runtime.ConfigDigest = "luci-external"
			calls := len(p.calls)
			p.mu.Unlock()
			if _, e = s.Preflight(context.Background(), Draft{Kind: "resume"}, true); e == nil {
				t.Fatal("external LuCI data-root change accepted by old migration")
			}
			status := s.Status(context.Background())
			if status.CanPlan || !strings.Contains(status.Reason, "登记") {
				t.Fatalf("stale registration not explained: %+v", status)
			}
			_, after, _ := s.store.Load()
			if string(before) != string(after) || len(p.calls) != calls {
				t.Fatal("read/preflight changed retained registration or invoked service")
			}
		})
	}
}

func TestExternalConfigurationBetweenStagesStopsWithoutRollback(t *testing.T) {
	for _, stage := range []string{"prepare", "stop", "copy", "verify", "switch", "start"} {
		t.Run(stage, func(t *testing.T) {
			s, m, _, p := setup(t)
			v := plan(t, s)
			p.externalAfter = stage
			task, e := s.Apply(context.Background(), v.Plan, "external-stage-change", v.Confirmation, true, true)
			if e != nil {
				t.Fatal(e)
			}
			task = wait(t, m, task.ID)
			if task.State == "succeeded" {
				t.Fatal("external modification accepted")
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.calls[len(p.calls)-1] != stage {
				t.Fatal("continued after external edit", p.calls)
			}
			if !strings.HasPrefix(p.runtime.ConfigDigest, "external") {
				t.Fatal("external configuration overwritten", p.runtime)
			}
		})
	}
}
func TestOldAndSamePathEditedRegistrationsAreReadOnlyAndNotResumed(t *testing.T) {
	for _, change := range []string{"legacy", "same-path"} {
		t.Run(change, func(t *testing.T) {
			s, m, _, p := setup(t)
			v := plan(t, s)
			p.fail = "start"
			task, e := s.Apply(context.Background(), v.Plan, "old-config-basis", v.Confirmation, true, true)
			if e != nil {
				t.Fatal(e)
			}
			wait(t, m, task.ID)
			st, raw, e := s.store.Load()
			if e != nil {
				t.Fatal(e)
			}
			if change == "legacy" {
				st.ConfiguredDigest = ""
				if _, e = s.store.Save(st, raw); e != nil {
					t.Fatal(e)
				}
			} else {
				p.runtime.ConfigDigest = "same-path-luci-edited"
			}
			_, before, _ := s.store.Load()
			if _, e = s.Preflight(context.Background(), Draft{Kind: "resume"}, true); e == nil {
				t.Fatal("unsafe resume accepted")
			}
			_, after, _ := s.store.Load()
			if string(before) != string(after) {
				t.Fatal("registration automatically rebased")
			}
		})
	}
}
