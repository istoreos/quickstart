package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"os"
	"strings"
	"testing"
)

type fixtureHost struct {
	blocks     string
	files      map[string]string
	outputs    map[string]string
	tools      map[string]bool
	failBlocks bool
	calls      []string
	resolved   map[string]string
}

func (h *fixtureHost) Output(_ context.Context, tool string, args ...string) ([]byte, error) {
	h.calls = append(h.calls, tool+" "+strings.Join(args, " "))
	if tool == "lsblk" {
		if h.failBlocks {
			return nil, fmt.Errorf("read failed")
		}
		return []byte(h.blocks), nil
	}
	if value, ok := h.outputs[tool]; ok {
		return []byte(value), nil
	}
	return nil, fmt.Errorf("unavailable: %s", tool)
}
func (h *fixtureHost) ReadFile(path string) ([]byte, error) {
	if value, ok := h.files[path]; ok {
		return []byte(value), nil
	}
	if path == ownership.SandboxPath || path == ownership.RootRecoveryPath || path == ownership.RootRestorePath || path == ownership.RootMaintenancePath {
		return nil, os.ErrNotExist
	}
	return nil, fmt.Errorf("missing %s", path)
}
func (h *fixtureHost) ReadDir(string) ([]string, error) { return []string{}, nil }
func (h *fixtureHost) LookPath(tool string) bool        { return h.tools[tool] }
func (h *fixtureHost) Resolve(path string) string {
	if value := h.resolved[path]; value != "" {
		return value
	}
	return path
}
func host(blocks string) *fixtureHost {
	return &fixtureHost{blocks: blocks, files: map[string]string{"/proc/self/mountinfo": "", "/proc/swaps": "Filename Type Size Used Priority\n", "/proc/mdstat": "Personalities : [raid1]\n", "/etc/quickstart/storage/system-points.json": `{"version":1,"records":[]}`}, tools: map[string]bool{}, outputs: map[string]string{}}
}
func resource(t *testing.T, s Snapshot, path, kind string) Resource {
	t.Helper()
	for _, r := range s.Resources {
		if r.CurrentPath == path && r.Kind == kind {
			return r
		}
	}
	t.Fatalf("missing %s %s: %+v", kind, path, s.Resources)
	return Resource{}
}

func TestFullInventoryKeepsSmallSystemMDAndForeignStructure(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sda","kname":"sda","path":"/dev/sda","maj:min":"8:0","type":"disk","size":1000000,"serial":"system","children":[{"name":"sda1","kname":"sda1","path":"/dev/sda1","maj:min":"8:1","type":"part","size":4096,"partuuid":"boot","fstype":"vfat","mountpoints":["/boot"]}]},{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"foreign","fstype":"LVM2_member"},{"name":"md0","kname":"md0","path":"/dev/md0","maj:min":"9:0","type":"raid1","size":900000,"fstype":"ext4","uuid":"array-fs","fssize":800000,"fsused":100000,"fsavail":650000}]}`)
	h.files["/proc/self/mountinfo"] = "1 0 8:1 / /boot rw - vfat /dev/sda1 rw\n"
	s := New(h).Snapshot(context.Background(), true)
	if !resource(t, s, "/dev/sda", "disk").Protected {
		t.Fatal("system parent unprotected")
	}
	if resource(t, s, "/dev/sdb", "disk").Owner != "foreign" {
		t.Fatal("foreign PV appeared empty")
	}
	f := resource(t, s, "/dev/md0", "filesystem")
	if *f.Capacity.BlockBytes != "900000" || *f.Capacity.FilesystemBytes != "800000" || *f.Capacity.AvailableBytes != "650000" {
		t.Fatal(f.Capacity)
	}
	if resource(t, s, "/dev/sda1", "partition").Capacity.FilesystemBytes != nil {
		t.Fatal("unknown filesystem capacity became zero")
	}
	for _, call := range h.calls {
		if strings.Contains(call, "autofix") || strings.Contains(call, "mkfs") || strings.Contains(call, "activate") {
			t.Fatal("read collector wrote: " + call)
		}
	}
}

func TestPartitionNameDoesNotBecomeFilesystemLabelOrIdentity(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":134217728,"serial":"test","children":[{"name":"sdb1","kname":"sdb1","path":"/dev/sdb1","maj:min":"8:17","type":"part","size":33554432,"partuuid":"partition-id","partlabel":"照片 与下载","fstype":"ext4","uuid":"filesystem-id","label":"files"}]}]}`)
	s := New(h).Snapshot(context.Background(), true)
	p := resource(t, s, "/dev/sdb1", "partition")
	f := resource(t, s, "/dev/sdb1", "filesystem")
	if p.Details["partitionName"] != "照片 与下载" || p.Identity.UUID != "partition-id" || f.Identity.UUID != "filesystem-id" || f.Details["label"] != "files" || f.Details["partitionName"] != "" {
		t.Fatal(p, f)
	}
}

func TestOverlayActualUpperBackingProtected(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":100000,"serial":"data","children":[{"name":"sdb1","kname":"sdb1","path":"/dev/sdb1","maj:min":"8:17","type":"part","size":90000,"fstype":"ext4","uuid":"upper"}]}]}`)
	h.files["/proc/self/mountinfo"] = "1 0 8:17 / /ext_overlay rw - ext4 /dev/sdb1 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/rom,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
	s := New(h).Snapshot(context.Background(), true)
	for _, r := range s.Resources {
		if !r.Protected {
			t.Fatalf("overlay ancestor not protected: %+v", r)
		}
	}
}

func TestFailedQueryRetainsSnapshotAndEmptyIsDifferent(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000,"serial":"data"}]}`)
	c := New(h)
	first := c.Snapshot(context.Background(), true)
	h.failBlocks = true
	stale := c.Snapshot(context.Background(), true)
	if stale.ReadState != Stale || len(stale.Resources) != len(first.Resources) || stale.Resources[0].ReadState != Stale {
		t.Fatal(stale)
	}
	if first.Resources[0].ReadState != Fresh {
		t.Fatal("caller snapshot mutated")
	}
	if New(h).Snapshot(context.Background(), true).ReadState != Unavailable {
		t.Fatal("first failure is not unavailable")
	}
	h.failBlocks = false
	h.blocks = `{"blockdevices":[]}`
	empty := c.Snapshot(context.Background(), true)
	if empty.ReadState != Fresh || len(empty.Resources) != 0 {
		t.Fatal(empty)
	}
}

func TestTopologyIgnoresUsageAndDuplicateIdentityDoesNotMergeDisks(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000,"serial":"same","fstype":"ext4","uuid":"cloned","fssize":800,"fsused":10},{"name":"sdc","kname":"sdc","path":"/dev/sdc","maj:min":"8:32","type":"disk","size":1000,"serial":"same","fstype":"ext4","uuid":"cloned","fssize":800,"fsused":10}]}`)
	c := New(h)
	first := c.Snapshot(context.Background(), true)
	h.blocks = strings.ReplaceAll(h.blocks, `"fsused":10`, `"fsused":20`)
	next := c.Snapshot(context.Background(), true)
	if first.TopologyRevision != next.TopologyRevision {
		t.Fatal("usage invalidated topology")
	}
	ids := map[string]bool{}
	for _, r := range next.Resources {
		if ids[r.ID] {
			t.Fatal("duplicate resource id")
		}
		ids[r.ID] = true
		if r.Identity.Reliable {
			t.Fatal("duplicate identity allowed writes")
		}
	}
}

func TestPartedRangeUsesActualLogicalSectors(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"nvme0n1","kname":"nvme0n1","path":"/dev/nvme0n1","maj:min":"259:0","type":"disk","size":40960000,"serial":"nvme","pttype":"gpt","children":[{"name":"nvme0n1p1","kname":"nvme0n1p1","path":"/dev/nvme0n1p1","maj:min":"259:1","type":"part","size":4096000,"partuuid":"one"}]}]}`)
	h.tools["parted"] = true
	h.outputs["parted"] = "BYT;\n/dev/nvme0n1:10000s:nvme:4096:4096:gpt:NVMe:;\n1:256s:1255s:1000s:ext4::;\n1:1256s:9994s:8739s:free;\n"
	s := New(h).Snapshot(context.Background(), true)
	p := resource(t, s, "/dev/nvme0n1p1", "partition")
	if p.Extent.StartSector != "256" || p.Extent.LogicalSectorBytes != "4096" {
		t.Fatal(p)
	}
	r := resource(t, s, "/dev/nvme0n1", "unallocated-range")
	if *r.Capacity.BlockBytes != "35794944" || r.Extent.LengthSectors != "8739" {
		t.Fatal(r)
	}
	encoded, err := json.Marshal(s)
	if err != nil || !strings.Contains(string(encoded), `"filesystemBytes":null`) {
		t.Fatal(string(encoded), err)
	}
}

func TestMDPartitionRangesBelongToArrayNotMember(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdc","kname":"sdc","path":"/dev/sdc","maj:min":"8:32","type":"disk","size":67108864,"serial":"member","pttype":"gpt","children":[{"name":"sdc1","kname":"sdc1","path":"/dev/sdc1","maj:min":"8:33","type":"part","size":66060288,"partuuid":"member-part","fstype":"linux_raid_member","children":[{"name":"md1","kname":"md1","path":"/dev/md1","maj:min":"9:1","type":"raid1","size":33554432,"pttype":"gpt","children":[{"name":"md1p1","kname":"md1p1","path":"/dev/md1p1","maj:min":"259:1","type":"part","size":16777216,"partuuid":"array-part"}]}]}]}]}`)
	h.tools["parted"] = true
	h.files["/sys/class/block/md1/md/uuid"] = "array-uuid"
	h.files["/sys/class/block/md1/md/sync_action"] = "idle"
	h.files["/sys/class/block/md1/md/degraded"] = "0"
	h.files["/sys/class/block/md1/md/array_state"] = "clean"
	h.outputs["parted"] = "BYT;\n/dev/md1:65536s:scsi:512:512:gpt:MD:;\n1:2048s:34815s:32768s:ext4::;\n1:34816s:65502s:30687s:free;\n"
	s := New(h).Snapshot(context.Background(), true)
	md := resource(t, s, "/dev/md1", "md")
	p := resource(t, s, "/dev/md1p1", "partition")
	free := resource(t, s, "/dev/md1", "unallocated-range")
	member := resource(t, s, "/dev/sdc1", "partition")
	if len(p.Parents) != 1 || p.Parents[0] != md.ID || p.Extent == nil || p.Extent.StartSector != "2048" || len(free.Parents) != 1 || free.Parents[0] != md.ID || member.Extent != nil {
		t.Fatalf("md layout or member geometry mixed: md=%+v part=%+v free=%+v member=%+v", md, p, free, member)
	}
}

func TestMissingBlockFieldIsFailureAndToolFailureIsNotUnsupported(t *testing.T) {
	h := host(`{}`)
	s := New(h).Snapshot(context.Background(), true)
	if s.ReadState != Unavailable {
		t.Fatal("missing block list became empty success")
	}
	for _, cap := range s.Capabilities {
		if cap.Feature == "thin" && cap.State == "unsupported" {
			t.Fatal("failed probe became unsupported")
		}
	}
}

func TestLVMOwnershipMetricsAndFailedReportPreserveRecords(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"disk","fstype":"LVM2_member"}]}`)
	h.tools["lvm"] = true
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"incus-data","vg_uuid":"vg1","vg_size":"1000000.00","vg_free":"100000.00"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"pool","lv_uuid":"pool1","lv_path":"","vg_uuid":"vg1","lv_size":"900000.00","segtype":"thin-pool","pool_lv":"","data_percent":"25.5","metadata_percent":"5.1"}]}]}`
	h.outputs["incus"] = `[{"driver":"lvm","config":{"lvm.vg_name":"incus-data"}}]`
	c := New(h)
	s := c.Snapshot(context.Background(), true)
	vg, ok := s.Resource("vg:vg1")
	if !ok || vg.Owner != "incus" || *vg.Capacity.VGFreeBytes != "100000" {
		t.Fatal(vg)
	}
	pool, ok := s.Resource("lv:pool1")
	if !ok || pool.Owner != "incus" || *pool.Capacity.DataUsedPercent != 25.5 || *pool.Capacity.MetadataUsedPercent != 5.1 {
		t.Fatal(pool)
	}
	h.outputs["incus"] = `{}`
	ownerFailed := c.Snapshot(context.Background(), true)
	knownOwner, _ := ownerFailed.Resource(pool.ID)
	if knownOwner.Owner != "incus" || knownOwner.ReadState != Stale {
		t.Fatal("owner failure replaced known owner", knownOwner)
	}
	h.outputs["lvs"] = `{}`
	next := c.Snapshot(context.Background(), true)
	stale, ok := next.Resource(pool.ID)
	if !ok || stale.ReadState != Stale {
		t.Fatal("failed LVM read dropped previous pool", next)
	}
	h.blocks = `{"blockdevices":[]}`
	disconnected := c.Snapshot(context.Background(), true)
	if _, ok := disconnected.Resource("vg:vg1"); ok {
		t.Fatal("removed physical source left an orphan VG")
	}
	if _, ok := disconnected.Resource(pool.ID); ok {
		t.Fatal("removed physical source left an orphan pool")
	}
	if percentage("NaN") != nil {
		t.Fatal("invalid percentage is JSON-unsafe")
	}
}

func TestFailedMountSourcePreservesProtectionAndFirstFailureIsUnknown(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":100000,"serial":"data","fstype":"ext4","uuid":"upper"}]}`)
	h.files["/proc/self/mountinfo"] = "1 0 8:16 / /ext_overlay rw - ext4 /dev/sdb rw\n2 1 0:40 / / rw - overlay overlay rw,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
	c := New(h)
	good := c.Snapshot(context.Background(), true)
	delete(h.files, "/proc/self/mountinfo")
	failed := c.Snapshot(context.Background(), true)
	r := resource(t, failed, "/dev/sdb", "disk")
	if !r.Protected || r.ReadState != Stale || len(r.Mounts) == 0 {
		t.Fatal("lost known system dependency", r)
	}
	for _, source := range failed.Sources {
		if source.ID == "mounts" && source.LastSuccessfulAt != good.SampledAt {
			t.Fatal("lost successful sample time", source)
		}
	}
	for i := 0; i < 3; i++ {
		next := c.Snapshot(context.Background(), true)
		current := resource(t, next, "/dev/sdb", "disk")
		if len(current.Consumers) != len(r.Consumers) || current.Details["dependencySampledAt"] != r.Details["dependencySampledAt"] {
			t.Fatal("stale reads accumulated facts or refreshed old time", current)
		}
	}
	first := New(h).Snapshot(context.Background(), true)
	if resource(t, first, "/dev/sdb", "disk").ReadState != Unavailable {
		t.Fatal("unknown dependency appeared fresh")
	}
}

func TestMissingPartedRetainsOnlyRangesWhoseDiskStillExists(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":5120000,"serial":"disk","pttype":"gpt"}]}`)
	h.tools["parted"] = true
	h.outputs["parted"] = "BYT;\n/dev/sdb:10000s:scsi:512:512:gpt:Test:;\n1:2048s:9994s:7947s:free;\n"
	c := New(h)
	good := c.Snapshot(context.Background(), true)
	old := resource(t, good, "/dev/sdb", "unallocated-range")
	h.tools["parted"] = false
	failed := c.Snapshot(context.Background(), true)
	r, ok := failed.Resource(old.ID)
	if !ok || r.ReadState != Stale {
		t.Fatal("missing tool discarded known range", failed)
	}
	h.blocks = `{"blockdevices":[]}`
	empty := c.Snapshot(context.Background(), true)
	if len(empty.Resources) != 0 {
		t.Fatal("removed disk retained an orphan range", empty)
	}
}

func TestDamagedOwnershipRegistryIsNeverPartiallyAccepted(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	h.tools["lvm"] = true
	h.outputs["pvs"] = `{"report":[{"pv":[]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"system","vg_uuid":"vg1","vg_size":"1000000","vg_free":"100000"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[]}]}`
	h.outputs["incus"] = `[]`
	h.files["/etc/quickstart/storage/owners.json"] = `{"vg1":"system","broken":123}`
	s := New(h).Snapshot(context.Background(), true)
	vg, _ := s.Resource("vg:vg1")
	if vg.Owner != "unknown" || sourceState(s, "ownership") != Unavailable {
		t.Fatal("partially decoded owner was accepted", vg, s.Sources)
	}
	h.files["/etc/quickstart/storage/owners.json"] = `{"vg1":"system"}`
	c := New(h)
	valid := c.Snapshot(context.Background(), true)
	known, _ := valid.Resource("vg:vg1")
	if known.Owner != "system" {
		t.Fatal("valid registration not accepted")
	}
	h.files["/etc/quickstart/storage/owners.json"] = `null`
	nullRegistry := c.Snapshot(context.Background(), true)
	kept, _ := nullRegistry.Resource("vg:vg1")
	if sourceState(nullRegistry, "ownership") != Unavailable || kept.Owner != "system" || kept.ReadState != Stale {
		t.Fatal("null registration replaced trusted owner", kept, nullRegistry.Sources)
	}
}

func TestCapabilityRevisionDescribesFinalOwnerProbeAndUnloadedThinIsUnknown(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	h.tools["incus"] = true
	h.outputs["incus"] = `[]`
	h.outputs["dmsetup"] = "linear v1.4.0\n"
	c := New(h)
	missing := c.Snapshot(context.Background(), true)
	h.files["/etc/init.d/lighthost"] = "installed"
	installed := c.Snapshot(context.Background(), true)
	if missing.CapabilityRevision == installed.CapabilityRevision {
		t.Fatal("revision ignores final owner result")
	}
	for _, cap := range installed.Capabilities {
		if cap.Feature == "thin" && cap.State != "unknown" {
			t.Fatal("unloaded target was declared unsupported", cap)
		}
	}
	if next := c.Snapshot(context.Background(), true); next.CapabilityRevision != installed.CapabilityRevision {
		t.Fatal("sampling time changed capability revision")
	}
}

// Regression discovered in M01's third review: partial PV loss must not erase
// known topology when the authoritative LVM report is unavailable.
func TestPartialPVLossAndFailedLVMReadRetainsKnownVG(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"one","fstype":"LVM2_member"},{"name":"sdc","kname":"sdc","path":"/dev/sdc","maj:min":"8:32","type":"disk","size":1000000,"serial":"two","fstype":"LVM2_member"}]}`)
	h.tools["lvm"] = true
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"},{"pv_name":"/dev/sdc","pv_uuid":"pv2","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"foreign-multipv","vg_uuid":"vg1","vg_size":"2000000","vg_free":"100000"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"pool","lv_uuid":"pool1","lv_path":"","vg_uuid":"vg1","lv_size":"1900000","segtype":"thin-pool","pool_lv":"","data_percent":"10","metadata_percent":"5"}]}]}`
	h.outputs["incus"] = `[]`
	h.files["/etc/quickstart/storage/owners.json"] = `{}`
	c := New(h)
	initial := c.Snapshot(context.Background(), true)
	if vg, ok := initial.Resource("vg:vg1"); !ok || len(vg.Parents) != 2 {
		t.Fatal("fixture did not discover both PV sources", vg)
	}
	h.blocks = `{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"one","fstype":"LVM2_member"}]}`
	h.outputs["lvs"] = `{}`
	partial := c.Snapshot(context.Background(), true)
	vg, vgPresent := partial.Resource("vg:vg1")
	pool, poolPresent := partial.Resource("lv:pool1")
	if !vgPresent || !poolPresent || vg.ReadState != Stale || pool.ReadState != Stale {
		t.Fatalf("partial PV loss discarded known VG/pool instead of retaining stale records: VG=%v pool=%v", vgPresent, poolPresent)
	}
	for _, r := range []Resource{vg, pool} {
		if r.Details["missingBackingResourceIDs"] == "[]" || r.Details["missingBackingResourceIDs"] == "" || len(r.Operations) == 0 {
			t.Fatal("missing backing or read-only reason was lost", r)
		}
	}
	// Repeated failure must preserve the same missing source, then removal of
	// the remaining source must prune the historical graph.
	again := c.Snapshot(context.Background(), true)
	kept, _ := again.Resource(vg.ID)
	if kept.Details["missingBackingResourceIDs"] != vg.Details["missingBackingResourceIDs"] {
		t.Fatal("missing roots drifted")
	}
	h.blocks = `{"blockdevices":[]}`
	removed := c.Snapshot(context.Background(), true)
	if _, ok := removed.Resource(vg.ID); ok {
		t.Fatal("all sources gone but VG retained")
	}
}

func TestRequestPermissionDoesNotMutateCachedInventory(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	s := New(h).Snapshot(context.Background(), true)
	readOnly := ForRequest(context.Background(), s)
	if readOnly.Has("authorization") {
		t.Fatal("untrusted context got write authorization")
	}
	root := ForRequest(WithWriteAccess(context.Background(), true), s)
	if !root.Has("authorization") || len(s.Capabilities) != len(root.Capabilities)-1 {
		t.Fatal("permission mutated source snapshot")
	}
}

type descriptorAliasHost struct{ *fixtureHost }

func (h descriptorAliasHost) Resolve(path string) string {
	if path == "/proc/self/fd/6" {
		return "/dev/sdc"
	}
	return path
}
func TestHistoricMountDescriptorCannotAliasTheReadersNewWriteHandle(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":100000,"serial":"mounted"},{"name":"sdc","kname":"sdc","path":"/dev/sdc","maj:min":"8:32","type":"disk","size":100000,"serial":"new-source"}]}`)
	h.files["/proc/self/mountinfo"] = "1 0 8:16 / /mnt/existing rw - ext4 /proc/self/fd/6 rw\n"
	s := New(descriptorAliasHost{h}).Snapshot(context.Background(), true)
	if len(resource(t, s, "/dev/sdb", "disk").Mounts) != 1 || len(resource(t, s, "/dev/sdc", "disk").Mounts) != 0 {
		t.Fatal("reader FD was confused with historic mount source", s.Resources)
	}
}

func TestBlockRevisionTracksSectorSizeAndFilesystemUUID(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":134217728,"log-sec":512,"serial":"data","fstype":"ext4","uuid":"original"}]}`)
	c := New(h)
	first := resource(t, c.Snapshot(context.Background(), true), "/dev/sdb", "disk")
	h.blocks = strings.ReplaceAll(h.blocks, `"log-sec":512`, `"log-sec":4096`)
	second := resource(t, c.Snapshot(context.Background(), true), "/dev/sdb", "disk")
	if first.Revision == second.Revision {
		t.Fatal("sector size change did not invalidate block proof")
	}
	h.blocks = strings.ReplaceAll(h.blocks, `"uuid":"original"`, `"uuid":"replaced"`)
	third := resource(t, c.Snapshot(context.Background(), true), "/dev/sdb", "disk")
	if second.Revision == third.Revision {
		t.Fatal("filesystem replacement did not invalidate block proof")
	}
}
