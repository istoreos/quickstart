package ext4

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type sparseImage struct {
	size     int64
	segments map[int64][]byte
}

func (r sparseImage) ReadAt(target []byte, offset int64) (int, error) {
	if offset < 0 || offset+int64(len(target)) > r.size {
		return 0, io.EOF
	}
	clear(target)
	for start, raw := range r.segments {
		left := offset
		if start > left {
			left = start
		}
		right := offset + int64(len(target))
		if end := start + int64(len(raw)); end < right {
			right = end
		}
		if right > left {
			copy(target[left-offset:right-offset], raw[left-start:right-start])
		}
	}
	return len(target), nil
}
func gptImage(sector, size uint64, parts map[uint32]Bounds) sparseImage {
	total := size / sector
	count, entrySize := uint32(128), uint32(128)
	entryBytes := int(count * entrySize)
	sectors := (uint64(entryBytes) + sector - 1) / sector
	entries := make([]byte, entryBytes)
	for number, b := range parts {
		entry := entries[int(number-1)*int(entrySize) : int(number)*int(entrySize)]
		entry[0] = 1
		entry[16] = byte(number)
		binary.LittleEndian.PutUint64(entry[32:40], b.Start)
		binary.LittleEndian.PutUint64(entry[40:48], b.End)
		copy(entry[56:], []byte("preserved label"))
	}
	header := func(current, alternate, entryStart uint64) []byte {
		raw := make([]byte, sector)
		copy(raw, []byte("EFI PART"))
		binary.LittleEndian.PutUint32(raw[8:12], 0x10000)
		binary.LittleEndian.PutUint32(raw[12:16], 92)
		binary.LittleEndian.PutUint64(raw[24:32], current)
		binary.LittleEndian.PutUint64(raw[32:40], alternate)
		binary.LittleEndian.PutUint64(raw[40:48], 2+sectors)
		binary.LittleEndian.PutUint64(raw[48:56], total-2-sectors)
		raw[56] = 71
		binary.LittleEndian.PutUint64(raw[72:80], entryStart)
		binary.LittleEndian.PutUint32(raw[80:84], count)
		binary.LittleEndian.PutUint32(raw[84:88], entrySize)
		binary.LittleEndian.PutUint32(raw[88:92], crc32.ChecksumIEEE(entries))
		binary.LittleEndian.PutUint32(raw[16:20], crc32.ChecksumIEEE(raw[:92]))
		return raw
	}
	mbr := make([]byte, sector)
	mbr[510] = 0x55
	mbr[511] = 0xaa
	mbr[450] = 0xee
	return sparseImage{int64(size), map[int64][]byte{0: mbr, int64(sector): header(1, total-1, 2), int64((total - 1) * sector): header(total-1, 1, total-1-sectors), int64(2 * sector): entries, int64((total - 1 - sectors) * sector): append([]byte(nil), entries...)}}
}
func TestGPTValidatesBothHeadersAndPreservesUnselectedEntries(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		t.Run(strconv.FormatUint(sector, 10), func(t *testing.T) {
			size := uint64(128 * 1024 * 1024)
			image := gptImage(sector, size, map[uint32]Bounds{1: {2048, 8191}})
			table, err := readGPT(image, sector, size)
			if err != nil {
				t.Fatal(err)
			}
			if n, _ := table.nextNumber(); n != 2 {
				t.Fatal("wrong empty slot")
			}
			changed := gptImage(sector, size, map[uint32]Bounds{1: {2048, 8191}, 2: {16384, 24575}})
			after, err := readGPT(changed, sector, size)
			if err != nil {
				t.Fatal(err)
			}
			if err = table.preserved(after, 2); err != nil {
				t.Fatal(err)
			}
			changed = gptImage(sector, size, map[uint32]Bounds{1: {2048, 8192}, 2: {16384, 24575}})
			after, err = readGPT(changed, sector, size)
			if err != nil {
				t.Fatal(err)
			}
			if table.preserved(after, 2) == nil {
				t.Fatal("other partition modification was accepted")
			}
			image.segments[int64(sector)][20] = 1
			if _, err = readGPT(image, sector, size); err == nil {
				t.Fatal("corrupt header accepted")
			}
		})
	}
}
func TestGPTRejectsHybridMissingBackupOverlapAndArithmeticBounds(t *testing.T) {
	for _, mutate := range []func(*sparseImage){func(r *sparseImage) { r.segments[0][466] = 0x83 }, func(r *sparseImage) { delete(r.segments, int64(128*1024*1024-512)) }, func(r *sparseImage) { r.segments[1024][128] = 13 }} {
		image := gptImage(512, 128*1024*1024, map[uint32]Bounds{1: {2048, 8191}})
		mutate(&image)
		if _, err := readGPT(image, 512, 128*1024*1024); err == nil {
			t.Fatal("damaged metadata accepted")
		}
	}
	overlap := gptImage(512, 128*1024*1024, map[uint32]Bounds{1: {2048, 8191}, 2: {4096, 10000}})
	if _, err := readGPT(overlap, 512, 128*1024*1024); err == nil {
		t.Fatal("overlap accepted")
	}
	for _, pair := range [][2]uint64{{^uint64(0), ^uint64(0)}, {99, 3}, {0, 4}} {
		if _, err := aligned(pair[0], pair[1], 512); err == nil {
			t.Fatal("invalid range accepted", pair)
		}
	}
	raw, err := json.Marshal(Bounds{Start: 9007199254740993, End: 9007199254741993})
	if err != nil || string(raw) != `{"start":"9007199254740993","end":"9007199254741993"}` {
		t.Fatal("large integers lost decimal-string contract", string(raw), err)
	}
}

type fakeReader struct {
	mu sync.Mutex
	s  inventory.Snapshot
}

func (r *fakeReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := json.Marshal(r.s)
	var copy inventory.Snapshot
	_ = json.Unmarshal(raw, &copy)
	copy.UsageFacts = append([]inventory.UsageFact(nil), r.s.UsageFacts...)
	return copy
}

type fakeProvider struct {
	reader                         *fakeReader
	calls                          []string
	formatErr, mountErr, configErr error
	parts                          map[uint32]Bounds
	fileData                       string
	mountedUUID, target            string
	configuredFilesystem           string
	sector                         uint64
	maskParents                    []string
}

func (p *fakeProvider) BeginHotplugMask(ctx context.Context, _ string) (context.Context, func() error, error) {
	p.calls = append(p.calls, "mask-begin")
	return ctx, func() error { p.calls = append(p.calls, "mask-end"); return nil }, nil
}

func (p *fakeProvider) BeginHotplugMasks(ctx context.Context, parents []string) (context.Context, func() error, error) {
	p.maskParents = append([]string(nil), parents...)
	return p.BeginHotplugMask(ctx, parents[0])
}

func TestOperationMaskParentsIncludesEveryDiskOnce(t *testing.T) {
	operations := []Operation{
		{Parent: inventory.Resource{CurrentPath: "/dev/loop7"}},
		{Parent: inventory.Resource{CurrentPath: "/dev/loop8"}},
		{Parent: inventory.Resource{CurrentPath: "/dev/loop7"}},
	}
	got := operationMaskParents(operations)
	if len(got) != 2 || got[0] != "loop7" || got[1] != "loop8" {
		t.Fatalf("wrong parents: %v", got)
	}
}

func fixture() (*fakeReader, *fakeProvider) {
	bytes := "134217728"
	r := &fakeReader{s: inventory.Snapshot{SchemaVersion: 1, ReadState: inventory.Fresh}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications", "ranges:disk"} {
		r.s.Sources = append(r.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	for _, feature := range []string{"partition", "ext4", "mount", "ext4-mount", "persistent-mount"} {
		r.s.Capabilities = append(r.s.Capabilities, inventory.Capability{Feature: feature, State: "ready"})
	}
	r.s.Capabilities = append(r.s.Capabilities, inventory.Capability{Feature: "lvm", State: "missing"}, inventory.Capability{Feature: "thin", State: "missing"}, inventory.Capability{Feature: "lighthost", State: "missing"})
	r.s.Resources = []inventory.Resource{{ID: "disk", Name: "test-disk", Kind: "disk", CurrentPath: "/dev/testdisk", Owner: "unknown", Identity: inventory.Identity{Key: "serial:unique", Reliable: true}, Revision: "disk-blank", ReadState: inventory.Fresh, Capacity: inventory.Capacity{BlockBytes: &bytes}, Details: map[string]string{"logicalSectorBytes": "512", "holdersState": "fresh", "majorMinor": "7:0"}}}
	return r, &fakeProvider{reader: r, parts: map[uint32]Bounds{}, sector: 512, fileData: "retained sentinel"}
}

func TestFormatExt4RequiresPartitionResource(t *testing.T) {
	r, p := fixture()
	service := New(r, execution.New(r, t.TempDir()), p)
	_, err := service.Preflight(context.Background(), []Draft{{
		Kind:       "format-ext4",
		ResourceID: "disk",
		MountPoint: "/mnt/files",
	}}, true)
	if err == nil || !strings.Contains(err.Error(), "FORMAT_REQUIRES_PARTITION") {
		t.Fatalf("whole-disk filesystem was not rejected: %v", err)
	}
	if len(p.calls) != 0 {
		t.Fatalf("rejected preflight performed writes: %v", p.calls)
	}
}
func (p *fakeProvider) Run(ctx context.Context, phase, tool string, args ...string) error {
	p.calls = append(p.calls, tool+" "+strings.Join(args, " "))
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	if tool == "parted" {
		if strings.Contains(strings.Join(args, " "), "mklabel") {
			p.reader.s.Resources[0].PartitionTable = "gpt"
			p.reader.s.Resources[0].Revision = "disk-gpt"
			return nil
		}
		if strings.Contains(strings.Join(args, " "), "mkpart") {
			start, _ := integer(strings.TrimSuffix(args[len(args)-2], "s"))
			end, _ := integer(strings.TrimSuffix(args[len(args)-1], "s"))
			p.parts[1] = Bounds{start, end}
			size := strconv.FormatUint((end-start+1)*512, 10)
			p.reader.s.Resources = append(p.reader.s.Resources, inventory.Resource{ID: "new-part", Name: "nvme0n1p1", Kind: "partition", CurrentPath: "/dev/nvme0n1p1", Parents: []string{"disk"}, ReadState: inventory.Fresh, Revision: "part-empty", Identity: inventory.Identity{Key: "part:unique", UUID: "part-uuid", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &size}, Extent: ptrExtent(extent(Bounds{start, end}, 512)), Details: map[string]string{"holdersState": "fresh", "logicalSectorBytes": "512", "majorMinor": "7:1", "kernelRangeState": "fresh", "kernelStart512": strconv.FormatUint(start, 10), "kernelLength512": strconv.FormatUint(end-start+1, 10)}})
			return nil
		}
	}
	if tool == "mkfs.ext4" {
		if p.formatErr != nil {
			p.fileData = "partially overwritten"
			return p.formatErr
		}
		uuid := ""
		for i, arg := range args {
			if arg == "-U" {
				uuid = args[i+1]
			}
		}
		p.fileData = ""
		block := &p.reader.s.Resources[1]
		block.Filesystem = "ext4"
		block.Revision = "part-ext4"
		p.reader.s.Resources = append(p.reader.s.Resources, inventory.Resource{ID: "filesystem:new", Name: "ext4", Kind: "filesystem", CurrentPath: block.CurrentPath, Parents: []string{block.ID}, Owner: "system", Filesystem: "ext4", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: block.Identity.Key, UUID: uuid, Reliable: true}, Revision: "fs-new"})
	}
	return nil
}
func ptrExtent(e inventory.Extent) *inventory.Extent                 { return &e }
func (p *fakeProvider) ValidateFormat(context.Context, uint64) error { return nil }
func (p *fakeProvider) GPT(context.Context, inventory.Resource) (GPT, error) {
	image := gptImage(p.sector, 128*1024*1024, p.parts)
	return readGPT(image, p.sector, 128*1024*1024)
}
func (p *fakeProvider) ClearLayoutRange(_ context.Context, intent LayoutRangeClear) error {
	if intent.Action != "ordinary-layout" || intent.GPTDigest == "" || intent.Disk.ID != "disk" {
		return errors.New("invalid range clear")
	}
	p.calls = append(p.calls, "clear-range")
	return nil
}
func (p *fakeProvider) CheckMount(context.Context, MountIntent) error { return nil }
func (p *fakeProvider) Mount(ctx context.Context, r inventory.Resource, path string) error {
	p.calls = append(p.calls, "mount")
	if p.mountErr != nil {
		return p.mountErr
	}
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	for i := range p.reader.s.Resources {
		if p.reader.s.Resources[i].ID == r.ID || len(p.reader.s.Resources[i].Parents) == 1 && p.reader.s.Resources[i].Parents[0] == r.ID {
			p.reader.s.Resources[i].Mounts = []string{path}
		}
	}
	return nil
}
func (p *fakeProvider) MountEditorFilesystem(ctx context.Context, r inventory.Resource, path, filesystem string) error {
	return p.Mount(ctx, r, path)
}
func (p *fakeProvider) MountExistingFilesystem(ctx context.Context, r inventory.Resource, path string, binding writeguard.FilesystemBinding) error {
	if binding.BlockID != r.ID || binding.Filesystem == "" {
		return errors.New("invalid existing filesystem binding")
	}
	return p.Mount(ctx, r, path)
}
func (p *fakeProvider) ConfigureFilesystemMount(ctx context.Context, uuid, target string, enabled bool, filesystem string) error {
	p.configuredFilesystem = filesystem
	if err := p.Fstab(ctx, uuid, target, enabled); err != nil {
		return err
	}
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	p.reader.s.UsageFacts = append(p.reader.s.UsageFacts, inventory.UUIDMountUsage(uuid, target))
	p.reader.s.UsageRevision = inventory.UsageRevision(p.reader.s.UsageFacts)
	return nil
}
func (p *fakeProvider) CheckFilesystemFstabMode(context.Context, string, string, bool, string) error {
	return nil
}
func (p *fakeProvider) Unmount(ctx context.Context, path string) error {
	p.calls = append(p.calls, "unmount")
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	for i := range p.reader.s.Resources {
		p.reader.s.Resources[i].Mounts = nil
	}
	return nil
}
func (p *fakeProvider) Fstab(ctx context.Context, uuid, target string, enabled bool) error {
	p.calls = append(p.calls, "fstab")
	if p.configErr != nil {
		return p.configErr
	}
	if enabled {
		p.mountedUUID = uuid
		p.target = target
	}
	return nil
}
func (p *fakeProvider) CheckFstab(context.Context, string, string) error { return p.configErr }
func (p *fakeProvider) CheckNoPendingFstab(context.Context) error        { return p.configErr }
func (p *fakeProvider) ConfigureMount(_ context.Context, uuid, target string, enabled bool) error {
	p.calls = append(p.calls, fmt.Sprint("policy ", enabled))
	if p.configErr != nil {
		return p.configErr
	}
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	p.reader.s.UsageFacts = append(p.reader.s.UsageFacts, inventory.UUIDMountUsage(uuid, target))
	p.reader.s.UsageRevision = inventory.UsageRevision(p.reader.s.UsageFacts)
	return nil
}
func (p *fakeProvider) EnsureNoAutoMount(ctx context.Context, uuid, target string) (bool, error) {
	for _, fact := range p.reader.s.UsageFacts {
		if fact.Kind == "fstab" && fact.UUID == uuid {
			return false, p.Fstab(ctx, uuid, "", false)
		}
	}
	if err := p.ConfigureMount(ctx, uuid, target, false); err != nil {
		return false, err
	}
	return true, nil
}
func (p *fakeProvider) CheckFstabMode(context.Context, string, string, bool) error {
	return p.configErr
}
func done(t *testing.T, tasks *execution.Manager, id string) execution.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task, err := tasks.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task did not finish")
	return execution.Task{}
}
func TestWholeDiskPlanFailureRetainsNewPartitionAndNeverMounts(t *testing.T) {
	r, p := fixture()
	p.formatErr = errors.New("injected mkfs failure")
	tasks := execution.New(r, t.TempDir())
	service := New(r, tasks, p)
	preview, err := service.Preflight(context.Background(), []Draft{{Kind: "prepare-ext4-disk", ResourceID: "disk", MountPoint: "/mnt/ext4-test"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 0 {
		t.Fatal("preflight executed writes", p.calls)
	}
	task, err := service.Apply(context.Background(), preview.Plan, "ext4-failure-123", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "failed" || strings.Contains(strings.Join(p.calls, " "), "mount") || p.fileData != "partially overwritten" {
		t.Fatal(result, p.calls, p.fileData)
	}
	clear, create := -1, -1
	for i, call := range p.calls {
		if call == "clear-range" {
			clear = i
		}
		if strings.Contains(call, " mkpart ") {
			create = i
		}
	}
	if clear < 0 || create < 0 || clear >= create {
		t.Fatal("new partition became visible before the signed range was cleared", p.calls)
	}
	if p.calls[0] != "mask-begin" || p.calls[len(p.calls)-1] != "mask-end" {
		t.Fatal("failed ordinary format did not restore hotplug scripts", p.calls)
	}
	found := false
	for _, r := range result.ObservedResources {
		if r.ID == "new-part" {
			found = true
		}
	}
	if !found {
		t.Fatal("new partition residual omitted")
	}
}
func mountedFixture() (*fakeReader, *fakeProvider) {
	r, p := fixture()
	r.s.Resources[0].PartitionTable = "gpt"
	r.s.Resources[0].Revision = "disk-gpt"
	partBytes := fmt.Sprint((200000 - 2048 + 1) * 512)
	part := inventory.Resource{Capacity: inventory.Capacity{BlockBytes: &partBytes}, ID: "part", Name: "sdb1", Kind: "partition", CurrentPath: "/dev/sdb1", Parents: []string{"disk"}, ReadState: inventory.Fresh, Revision: "part-ext4", Filesystem: "ext4", Extent: ptrExtent(extent(Bounds{2048, 200000}, 512)), Identity: inventory.Identity{Key: "part:unique", UUID: "part-uuid", Reliable: true}, Details: map[string]string{"holdersState": "fresh", "kernelRangeState": "fresh", "kernelStart512": "2048", "kernelLength512": fmt.Sprint(200000 - 2048 + 1)}}
	fs := inventory.Resource{ID: "filesystem:existing", Name: "ext4", Kind: "filesystem", CurrentPath: part.CurrentPath, Parents: []string{"part"}, ReadState: inventory.Fresh, Revision: "fs", Filesystem: "ext4", Owner: "system", Identity: inventory.Identity{Key: part.Identity.Key, UUID: "12dc814b-b9b0-4cab-898a-4fd8b15866ce", Reliable: true}}
	r.s.Resources = append(r.s.Resources, part, fs)
	return r, p
}
func TestMountExistingIsIndependentOfLVMAndPreservesUUIDAndFiles(t *testing.T) {
	r, p := mountedFixture()
	tasks := execution.New(r, t.TempDir())
	service := New(r, tasks, p)
	uuid := r.s.Resources[2].Identity.UUID
	preview, err := service.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/existing"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.Apply(context.Background(), preview.Plan, "keep-files-mount-123", "", true, true)
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "succeeded" || p.fileData != "retained sentinel" || p.mountedUUID != uuid || strings.Contains(strings.Join(p.calls, " "), "mkfs") || strings.Contains(strings.Join(p.calls, " "), "parted") {
		t.Fatal(result, p.calls, p.fileData, p.mountedUUID)
	}
}
func TestWholePlanGuardAndUnsupportedMBRBeforeWrites(t *testing.T) {
	r, p := fixture()
	r.s.Resources[0].Protected = true
	tasks := execution.New(r, t.TempDir())
	service := New(r, tasks, p)
	if _, err := service.Preflight(context.Background(), []Draft{{Kind: "prepare-ext4-disk", ResourceID: "disk", MountPoint: "/mnt/test"}}, true); err == nil || len(p.calls) > 0 {
		t.Fatal("system wipe admitted", err, p.calls)
	}
	r.s.Resources[0].Protected = false
	r.s.Resources[0].PartitionTable = "dos"
	r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "free", Kind: "unallocated-range", Parents: []string{"disk"}, CurrentPath: "/dev/testdisk", Identity: r.s.Resources[0].Identity, ReadState: inventory.Fresh, Extent: ptrExtent(extent(Bounds{2048, 250000}, 512))})
	if _, err := service.Preflight(context.Background(), []Draft{{Kind: "create-ext4-in-range", ResourceID: "free", MountPoint: "/mnt/test"}}, true); err == nil || !strings.Contains(err.Error(), "PARTITION_TABLE_UNSUPPORTED") {
		t.Fatal(err)
	}
}

func TestMBRExistingFilesystemRemainsUsableButStaleKernelRangeIsRejected(t *testing.T) {
	r, p := mountedFixture()
	r.s.Resources[0].PartitionTable = "dos"
	service := New(r, execution.New(r, t.TempDir()), p)
	drafts := []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/existing"}}
	if _, err := service.Preflight(context.Background(), drafts, true); err != nil {
		t.Fatal("ordinary MBR EXT4 was forced into GPT/LVM", err)
	}
	r.s.Resources[1].Details["kernelStart512"] = "4096"
	if _, err := service.Preflight(context.Background(), drafts, true); err == nil || !strings.Contains(err.Error(), "KERNEL_RANGE_MISMATCH") {
		t.Fatal("stale kernel node accepted", err)
	}
	if len(p.calls) != 0 {
		t.Fatal("preflight wrote", p.calls)
	}
}
func TestClearConfirmationAndWholePlanValidationPrecedeFirstWrite(t *testing.T) {
	r, p := fixture()
	service := New(r, execution.New(r, t.TempDir()), p)
	draft := Draft{Kind: "prepare-ext4-disk", ResourceID: "disk", MountPoint: "/mnt/new"}
	preview, err := service.Preflight(context.Background(), []Draft{draft}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		typed string
		ack   bool
	}{{"wrong", true}, {preview.Confirmation, false}} {
		if _, err = service.Apply(context.Background(), preview.Plan, "bad-confirm-123", test.typed, test.ack, true); err == nil {
			t.Fatal("missing scope confirmation accepted")
		}
	}
	if _, err = service.Preflight(context.Background(), []Draft{draft, {Kind: "format-ext4", ResourceID: "missing", MountPoint: "/mnt/other"}}, true); err == nil {
		t.Fatal("partial plan was admitted")
	}
	if len(p.calls) != 0 {
		t.Fatal("unconfirmed/cancelled preflight wrote", p.calls)
	}
}
func TestKernelNamesOnlyAnticipatedForConfigConflictChecks(t *testing.T) {
	for _, test := range []struct{ disk, expected string }{{"/dev/sda", "/dev/sda3"}, {"/dev/vda", "/dev/vda3"}, {"/dev/nvme0n1", "/dev/nvme0n1p3"}, {"/dev/mmcblk0", "/dev/mmcblk0p3"}} {
		if actual := plannedSource(Operation{Kind: "create-ext4-in-range", Parent: inventory.Resource{CurrentPath: test.disk}, Number: 3}); actual != test.expected {
			t.Fatal(actual, test.expected)
		}
	}
}
func TestApplicationReferencesBlockDestructiveAndUnmountActions(t *testing.T) {
	for _, kind := range []string{"format-ext4", "delete-unused-partition", "unmount"} {
		r, p := mountedFixture()
		r.s.Resources[1].Details["partitionNumber"] = "1"
		p.parts[1] = Bounds{2048, 200000}
		r.s.Resources[1].Consumers = []inventory.Consumer{{ID: "app:samba4:/mnt/data/share"}}
		if kind == "unmount" {
			r.s.Resources[1].Mounts = []string{"/mnt/data"}
			r.s.Resources[2].Mounts = []string{"/mnt/data"}
		}
		service := New(r, execution.New(r, t.TempDir()), p)
		if _, err := service.Preflight(context.Background(), []Draft{{Kind: kind, ResourceID: "part", MountPoint: "/mnt/new"}}, true); err == nil || !strings.Contains(err.Error(), "APPLICATION_BUSY") {
			t.Fatal(kind, err)
		}
	}
}

func (p *fakeProvider) RunBlock(ctx context.Context, phase, tool string, source BlockIntent, args ...string) error {
	return p.Run(ctx, phase, tool, args...)
}

func (p *fakeProvider) MountFilesystem(ctx context.Context, r inventory.Resource, path string, b writeguard.FilesystemBinding) error {
	return p.Mount(ctx, r, path)
}
func (p *fakeProvider) UnmountFilesystem(ctx context.Context, r inventory.Resource, path string, b writeguard.FilesystemBinding) error {
	return p.Unmount(ctx, path)
}
