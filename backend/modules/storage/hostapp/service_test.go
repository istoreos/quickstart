package hostapp

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type reader struct{ s inventory.Snapshot }

func (r *reader) Snapshot(context.Context, bool) inventory.Snapshot { return r.s }
func ptr(s string) *string                                          { return &s }
func fixture() inventory.Snapshot {
	s := inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{}, Sources: []inventory.Source{}, Capabilities: []inventory.Capability{}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		s.Sources = append(s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	for _, id := range []string{"lvm", "thin", "thin-check", "thin-size"} {
		s.Capabilities = append(s.Capabilities, inventory.Capability{Feature: id, State: "ready"})
	}
	for _, id := range []string{"management", "host"} {
		s.Resources = append(s.Resources, inventory.Resource{ID: id, Name: id, Kind: "disk", Identity: inventory.Identity{Key: "serial:" + id, Reliable: true}, ReadState: inventory.Fresh, Revision: "one", CurrentPath: "/dev/" + id, Capacity: inventory.Capacity{BlockBytes: ptr("2147483648")}, Details: map[string]string{"logicalSectorBytes": "512"}, Mounts: []string{}, Consumers: []inventory.Consumer{}})
	}
	s.Resources = append(s.Resources, inventory.Resource{ID: "fs", Name: "management", Kind: "filesystem", Filesystem: "ext4", Parents: []string{"fixture-lv"}, Identity: inventory.Identity{Key: "fs:uuid", UUID: "uuid", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Capacity: inventory.Capacity{FilesystemBytes: ptr("2147483648")}, Details: map[string]string{}, Mounts: []string{"/mnt/manage"}, Consumers: []inventory.Consumer{}})
	s.Resources = append(s.Resources, inventory.Resource{ID: "fixture-lv", Kind: "lv", Owner: "system", Parents: []string{"management"}, Identity: inventory.Identity{Key: "lv:fixture", UUID: "fixture-lv", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Details: map[string]string{"systemOwnershipState": "verified", "systemVolumePurpose": "generic", "systemVolumeState": "mounted"}})
	return s
}

type provider struct {
	mu            sync.Mutex
	calls         []string
	fail          string
	free          string
	ready         bool
	created       bool
	creates       int
	runtime       string
	config        string
	externalAfter string
}

func (p *provider) record(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, name)
	if p.externalAfter == name {
		p.config = "external-during-" + name
	}
	if p.fail == name {
		return errors.New("injected " + name)
	}
	return nil
}
func (p *provider) Prerequisites(context.Context, appvolume.Binding) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail == "prerequisites" {
		return "", errors.New("runtime missing")
	}
	return p.runtime, nil
}
func (p *provider) Check(context.Context, appvolume.Binding) (*string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail == "check" {
		return nil, errors.New("wrong mount")
	}
	return ptr(p.free), nil
}
func (p *provider) Prepare(_ context.Context, b appvolume.Binding) (appvolume.Binding, error) {
	b.Inode = 20
	return b, p.record("prepare")
}
func (p *provider) Configure(_ context.Context, s State) (string, error) {
	if e := p.record("configure"); e != nil {
		return "", e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.config = s.Management.Path
	if s.Pool != nil {
		p.config += "|" + s.Pool.Name
	}
	written := p.config
	if p.externalAfter == "configure" {
		p.config = "external-after-configure"
	}
	return written, nil
}
func (p *provider) Configuration(context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.config, nil
}
func (p *provider) CheckRegisteredConfig(context.Context, State) error { return nil }
func (p *provider) Start(context.Context, State) error                 { return p.record("start") }
func (p *provider) Verify(_ context.Context, _ State, _ string, checkpoint func(string, string) error) (string, error) {
	if e := p.record("verify"); e != nil {
		return "", e
	}
	p.mu.Lock()
	p.ready = true
	p.mu.Unlock()
	return "owner-operation", nil
}
func (p *provider) OwnerReady(context.Context, State, string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ready, nil
}
func (p *provider) CreatePool(_ context.Context, proof PoolSource, name string) (Pool, error) {
	r := proof.Resource
	p.mu.Lock()
	if !p.created {
		p.created = true
		p.creates++
	}
	p.mu.Unlock()
	return Pool{Name: name, SourceID: r.ID, Identity: r.Identity.Key, PVUUID: "pv", VGUUID: "vg", VGName: name, ThinUUID: "thin"}, p.record("pool")
}
func (p *provider) CheckPool(context.Context, Pool) error { return p.record("check-pool") }
func setup(t *testing.T) (*Service, *provider, *execution.Manager, *reader) {
	t.Helper()
	r := &reader{s: fixture()}
	p := &provider{free: "1073741824", runtime: "runtime-one", config: "config-initial"}
	base, e := os.MkdirTemp("/tmp", "quickstart-host-unit-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	m := execution.New(r, filepath.Join(base, "tasks"))
	return New(r, m, p, Store{Path: filepath.Join(base, "host.json")}), p, m, r
}
func run(t *testing.T, s *Service, m *execution.Manager, d Draft, key string) execution.Task {
	t.Helper()
	preview, e := s.Preflight(context.Background(), d, true)
	if e != nil {
		t.Fatal(e)
	}
	task, e := s.Apply(context.Background(), preview.Plan, key, preview.Confirmation, true, true, "transient-valid-session")
	if e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, e = m.Get(task.ID)
		if e != nil {
			t.Fatal(e)
		}
		if task.State != "running" && task.State != "queued" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timeout")
	return task
}
func TestManagementHandoffAndDedicatedPoolAreDurableAndIdempotent(t *testing.T) {
	s, p, m, _ := setup(t)
	d := Draft{Kind: "management", ResourceID: "fs", Path: "/mnt/manage/lighthost"}
	preview, e := s.Preflight(context.Background(), d, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, raw, e := s.store.Load(); e != nil || len(raw) > 0 {
		t.Fatalf("preflight wrote: %s %v", raw, e)
	}
	if len(p.calls) != 0 {
		t.Fatal(p.calls)
	}
	task := run(t, s, m, d, "management-one")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	st, raw, e := s.store.Load()
	if e != nil || st.Phase != "active" || st.Management.Inode != 20 {
		t.Fatal(st, e)
	}
	if strings.Contains(string(raw), "transient-valid-session") {
		t.Fatal("persisted session")
	}
	for range 3 {
		if !s.Status(context.Background(), "session").Ready {
			t.Fatal("not ready")
		}
	}
	p.mu.Lock()
	before := len(p.calls)
	p.mu.Unlock()
	again, e := s.Apply(context.Background(), task.Plan, "management-one", preview.Confirmation, true, true, "session")
	if e != nil || again.ID != task.ID {
		t.Fatal(e)
	}
	p.mu.Lock()
	if len(p.calls) != before {
		t.Fatal("replayed")
	}
	p.mu.Unlock()
	task = run(t, s, m, Draft{Kind: "create-pool", ResourceID: "host"}, "host-pool-one")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	st, _, e = s.store.Load()
	if e != nil || st.Pool == nil || st.Pool.SourceID != "host" || p.creates != 1 {
		t.Fatal(st, e)
	}
	if _, e = s.Preflight(context.Background(), Draft{Kind: "create-pool", ResourceID: "host"}, true); e == nil {
		t.Fatal("generic subsequent owner edits allowed")
	}
}
func TestEveryFailureRetainsIntentAndExplicitResume(t *testing.T) {
	for _, stage := range []string{"prepare", "configure", "start", "verify"} {
		t.Run(stage, func(t *testing.T) {
			s, p, m, _ := setup(t)
			p.fail = stage
			task := run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "fail-"+stage)
			if task.State != "failed" && task.State != "interrupted" {
				t.Fatal(task)
			}
			st, raw, e := s.store.Load()
			if e != nil || len(raw) == 0 || st.Phase == "active" {
				t.Fatal(st, e)
			}
			fresh := New(s.reader, m, p, s.store)
			p.mu.Lock()
			count := len(p.calls)
			p.mu.Unlock()
			_ = fresh.Status(context.Background(), "session")
			p.mu.Lock()
			if len(p.calls) != count {
				t.Fatal("status wrote")
			}
			p.fail = ""
			p.mu.Unlock()
			if task.State == "interrupted" {
				if _, e = m.Reconcile(context.Background(), task.ID, true, true); e != nil {
					t.Fatal(e)
				}
			}
			task = run(t, fresh, m, Draft{Kind: "resume"}, "resume-"+stage)
			if task.State != "succeeded" {
				t.Fatal(task)
			}
		})
	}
}
func TestPlanRejectsChangedRuntimeSpaceIdentityAndPermissions(t *testing.T) {
	for _, change := range []string{"runtime", "space", "identity", "permission", "ack", "confirmation"} {
		t.Run(change, func(t *testing.T) {
			s, p, m, r := setup(t)
			preview, e := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true)
			if e != nil {
				t.Fatal(e)
			}
			confirm, ack, allowed := preview.Confirmation, true, true
			switch change {
			case "runtime":
				p.runtime = "changed"
			case "space":
				p.free = "1024"
			case "identity":
				r.s.Resources[0].Identity.Key = "replacement"
			case "permission":
				allowed = false
			case "ack":
				ack = false
			case "confirmation":
				confirm = "wrong"
			}
			task, e := s.Apply(context.Background(), preview.Plan, "changed-"+change, confirm, ack, allowed, "session")
			if e == nil {
				for range 100 {
					task, e = m.Get(task.ID)
					if e != nil {
						t.Fatal(e)
					}
					if task.State != "queued" && task.State != "running" {
						break
					}
					time.Sleep(time.Millisecond)
				}
				if task.State == "succeeded" {
					t.Fatal("accepted changed facts")
				}
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			for _, call := range p.calls {
				if call == "configure" || call == "start" || call == "pool" || call == "verify" {
					t.Fatal("unsafe next step", p.calls)
				}
			}
		})
	}
}
func TestStoppedMissingAndUnsupportedLocationsAreDistinct(t *testing.T) {
	s, p, _, r := setup(t)
	p.fail = "prerequisites"
	if _, e := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true); e == nil || !strings.Contains(e.Error(), "runtime missing") {
		t.Fatal(e)
	}
	p.fail = "check"
	if _, e := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true); e == nil || !strings.Contains(e.Error(), "wrong mount") {
		t.Fatal(e)
	}
	p.fail = ""
	for _, path := range []string{"/overlay/lighthost", "/mnt/manage/lighthostX", "/mnt/manage/other"} {
		if _, e := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs", Path: path}, true); e == nil {
			t.Fatal(path)
		}
	}
	r.s.Resources[2].ReadOnly = true
	if _, e := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true); e == nil {
		t.Fatal("readonly target accepted")
	}
	_ = os.ErrNotExist
}

func TestApprovedEmptySourceCannotBeReapprovedAfterNewLayout(t *testing.T) {
	snapshot := fixture()
	source, _ := snapshot.Resource("host")
	proof, e := CaptureSource(snapshot, source)
	if e != nil {
		t.Fatal(e)
	}
	snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: "new-data", Kind: "partition", Parents: []string{"host"}, Identity: inventory.Identity{Key: "new-part", UUID: "new-part", Reliable: true}, Filesystem: "ext4", ReadState: inventory.Fresh, Revision: "new-layout", Capacity: inventory.Capacity{BlockBytes: ptr("1073741824")}})
	if e = CheckSource(snapshot, proof); e == nil {
		t.Fatal("new layout accepted under original scope")
	}
}
func TestGeometryChangesCannotReachTheIncusReceiver(t *testing.T) {
	s, p, m, r := setup(t)
	task := run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "geometry-management")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	p.fail = "pool"
	task = run(t, s, m, Draft{Kind: "create-pool", ResourceID: "host"}, "geometry-pool")
	if task.State == "succeeded" {
		t.Fatal("fault ignored")
	}
	r.s.Resources[1].Capacity.BlockBytes = ptr("4294967296")
	p.fail = ""
	if _, e := s.Preflight(context.Background(), Draft{Kind: "resume"}, true); e == nil {
		t.Fatal("changed geometry signed on resume")
	}
}
func TestCompositionMustRunOwnerVerification(t *testing.T) {
	s, p, m, r := setup(t)
	task := run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "composition-management")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	p.fail = "verify"
	p.ready = false
	step, e := s.LayoutStep(context.Background(), r.s, "host", "qs_host_0123456789abcdef", "session")
	if e != nil {
		t.Fatal(e)
	}
	if e = step.Run(context.Background()); e == nil {
		t.Fatal("composition ignored owner failure")
	}
	st, _, e := s.store.Load()
	if e != nil || st.Phase == "active" {
		t.Fatal("unverified active", st, e)
	}
}

func TestManagementLVRejectsOtherApplicationConsumers(t *testing.T) {
	s, _, _, r := setup(t)
	r.s.Resources[2].Consumers = []inventory.Consumer{{ID: "app:dockerd:/mnt/manage/docker", Destination: "/mnt/manage/docker"}}
	if _, e := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true); e == nil {
		t.Fatal("management LV shared with Docker was accepted")
	}
}

func TestExistingOrdinaryManagementRecordRemainsReadableAndResumable(t *testing.T) {
	s, p, _, r := setup(t)
	r.s.Resources[2].Parents = []string{"management"}
	binding, err := appvolume.Proof(r.s, "fs", "/mnt/manage/lighthost", "/mnt/manage", "/", true, "lighthost-management")
	if err != nil {
		t.Fatal(err)
	}
	state := State{Version: 1, Phase: "preparing", Management: binding, ConfigDigest: p.config, Intent: Parameters{Kind: "management", Management: binding, ConfigDigest: p.config, OwnerKey: "existing", ReturnTo: "/storage?tab=pools"}}
	if _, err = s.store.Save(state, nil); err != nil {
		t.Fatal(err)
	}
	if status := s.Status(context.Background(), "session"); status.State == nil || status.State.Management.ResourceID != "fs" {
		t.Fatal(status)
	}
	if _, err = s.Preflight(context.Background(), Draft{Kind: "resume"}, true); err != nil {
		t.Fatal(err)
	}
}

func (p *provider) Source(_ context.Context, s inventory.Snapshot, r inventory.Resource) (PoolSource, error) {
	return CaptureSource(s, r)
}

func TestUnknownPartitionRangeNeverGetsAnErasePlan(t *testing.T) {
	s, _, m, r := setup(t)
	task := run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "unknown-part-management")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	r.s.Resources[0].PartitionTable = "gpt"
	r.s.Resources[1].Kind = "partition"
	r.s.Resources[1].Parents = []string{"management"}
	r.s.Resources[1].Identity.UUID = "partition-uuid"
	r.s.Resources[1].Extent = nil
	if _, e := s.Preflight(context.Background(), Draft{Kind: "create-pool", ResourceID: "host"}, true); e == nil {
		t.Fatal("unknown partition range approved")
	}
}

func (p *provider) Installation(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail == "prerequisites" {
		return errors.New("runtime missing")
	}
	return nil
}

func TestUnavailableOwnerInstallationDisablesPlanning(t *testing.T) {
	s, p, _, _ := setup(t)
	p.fail = "prerequisites"
	status := s.Status(context.Background(), "session")
	if status.CanPlan || status.Ready || status.Reason != "runtime missing" {
		t.Fatal(status)
	}
}

func TestFinalSourceCheckRejectsKernelRangeChangedBehindOriginalGPT(t *testing.T) {
	snapshot := fixture()
	parent := snapshot.Resources[0]
	parent.PartitionTable = "gpt"
	snapshot.Resources[0] = parent
	source := snapshot.Resources[1]
	source.Kind = "partition"
	source.Parents = []string{parent.ID}
	source.Capacity.BlockBytes = ptr("1073741824")
	source.Extent = &inventory.Extent{StartSector: "2048", LengthSectors: "2097152", LogicalSectorBytes: "512"}
	source.Details = map[string]string{"logicalSectorBytes": "512", "kernelRangeState": "fresh", "kernelStart512": "2048", "kernelLength512": "2097152"}
	snapshot.Resources[1] = source
	snapshot.Sources = append(snapshot.Sources, inventory.Source{ID: "ranges:" + parent.ID, ReadState: inventory.Fresh})
	proof, e := CaptureSource(snapshot, source)
	if e != nil {
		t.Fatal(e)
	}
	changed := map[string]string{}
	for k, v := range source.Details {
		changed[k] = v
	}
	changed["kernelStart512"] = "4096"
	snapshot.Resources[1].Details = changed
	if sameGeometry(snapshot.Resources[1], proof.Resource) {
		t.Fatal("kernel mapping drift treated as same geometry")
	}
	if e = CheckSource(snapshot, proof); e == nil {
		t.Fatal("current kernel range not requalified")
	}
}

func systemManagementFixture(r *reader) {
	disk := inventory.Resource{ID: "system-disk", Kind: "disk", Identity: inventory.Identity{Key: "serial:system-disk", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Details: map[string]string{}, Capacity: inventory.Capacity{BlockBytes: ptr("2147483648")}}
	vg := inventory.Resource{ID: "vg", Kind: "vg", Owner: "system", Parents: []string{disk.ID}, Identity: inventory.Identity{Key: "vg:one", UUID: "vg-one", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Details: map[string]string{}}
	pool := inventory.Resource{ID: "pool", Kind: "thin-pool", Owner: "system", Parents: []string{vg.ID}, Identity: inventory.Identity{Key: "pool:one", UUID: "pool-one", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Capacity: inventory.Capacity{BlockBytes: ptr("2147483648")}, Details: map[string]string{"thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "error_if_no_space", "discards": "passdown", "thinDiscard": "passdown", "thinDataUsedBlocks": "10", "thinDataTotalBlocks": "32768", "chunk_size": "65536", "thinMetadataUsedBlocks": "10", "thinMetadataTotalBlocks": "4096", "lv_metadata_size": "16777216", "thinMetadataLowWatermark": "32"}}
	lv := inventory.Resource{ID: "management-lv", Kind: "lv", Owner: "system", Parents: []string{pool.ID}, Identity: inventory.Identity{Key: "lv:one", UUID: "lv-one", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Capacity: inventory.Capacity{BlockBytes: ptr("1073741824")}, Details: map[string]string{"systemOwnershipState": "verified", "systemVolumePurpose": "lighthost-management", "systemVolumeState": "unattached", "segtype": "thin"}}
	fs := inventory.Resource{ID: "management-fs", Kind: "filesystem", Filesystem: "ext4", Parents: []string{lv.ID}, Identity: inventory.Identity{Key: "fs:management", UUID: "management-uuid", Reliable: true}, ReadState: inventory.Fresh, Revision: "one", Mounts: []string{"/mnt/system-management"}, Capacity: inventory.Capacity{FilesystemBytes: ptr("1073741824")}, Details: map[string]string{}}
	r.s.Resources = append(r.s.Resources, disk, vg, pool, lv, fs)
}
func TestDedicatedSystemManagementVolumeUsesSameQualifiedEXT4Handoff(t *testing.T) {
	s, p, _, r := setup(t)
	systemManagementFixture(r)
	draft := Draft{Kind: "management", ResourceID: "management-fs"}
	preview, e := s.Preflight(context.Background(), draft, true)
	if e != nil {
		t.Fatal(e)
	}
	if preview.Management.UUID != "management-uuid" || preview.MinimumAvailableBytes != 805306368 {
		t.Fatal(preview)
	}
	p.free = "536870912"
	if _, e = s.Preflight(context.Background(), draft, true); e == nil {
		t.Fatal("actual insufficient space accepted")
	}
	p.free = "1073741824"
	for i := range r.s.Resources {
		if r.s.Resources[i].ID == "management-lv" {
			r.s.Resources[i].Details["systemVolumePurpose"] = "docker"
		}
	}
	if _, e = s.Preflight(context.Background(), draft, true); e == nil {
		t.Fatal("other owner's purpose accepted")
	}
}

func TestExternalConfigurationInvalidatesInterruptedHandoff(t *testing.T) {
	s, p, m, _ := setup(t)
	p.fail = "start"
	run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "external-host-original")
	_, before, e := s.store.Load()
	if e != nil {
		t.Fatal(e)
	}
	p.mu.Lock()
	p.fail = ""
	p.config = "external-data-dir-or-storage-pool"
	count := len(p.calls)
	p.mu.Unlock()
	if _, e = s.Preflight(context.Background(), Draft{Kind: "resume"}, true); e == nil {
		t.Fatal("external LightHost config accepted for old handoff")
	}
	status := s.Status(context.Background(), "session")
	if status.CanPlan || !strings.Contains(status.Reason, "登记") {
		t.Fatalf("stale registration not explained: %+v", status)
	}
	_, after, _ := s.store.Load()
	if string(before) != string(after) || len(p.calls) != count {
		t.Fatal("external config review changed retained state or invoked owner")
	}
}

func TestExternalConfigurationBetweenHostStagesStopsWithoutReconfigure(t *testing.T) {
	for _, stage := range []string{"prepare", "configure", "start"} {
		t.Run(stage, func(t *testing.T) {
			s, p, m, _ := setup(t)
			p.externalAfter = stage
			task := run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "external-stage-"+stage)
			if task.State == "succeeded" {
				t.Fatal("external modification accepted")
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.calls[len(p.calls)-1] != stage {
				t.Fatal("continued after external edit", p.calls)
			}
			if !strings.HasPrefix(p.config, "external") {
				t.Fatal("external configuration overwritten", p.config)
			}
		})
	}
}
func TestLegacyHostCheckpointIsRetainedButCannotContinue(t *testing.T) {
	s, p, m, _ := setup(t)
	p.fail = "start"
	run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "old-host-basis")
	st, raw, e := s.store.Load()
	if e != nil {
		t.Fatal(e)
	}
	st.ConfigDigest = ""
	before, e := s.store.Save(st, raw)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Preflight(context.Background(), Draft{Kind: "resume"}, true); e == nil {
		t.Fatal("legacy checkpoint adopted current external config")
	}
	_, after, _ := s.store.Load()
	if string(before) != string(after) {
		t.Fatal("legacy record replaced")
	}
}
