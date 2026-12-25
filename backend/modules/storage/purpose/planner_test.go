package purpose

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type fixture struct {
	s      inventory.Snapshot
	table  ext4.GPT
	writes int
}

func (f *fixture) BeginHotplugMasks(ctx context.Context, _ []string) (context.Context, func() error, error) {
	return ctx, func() error { return nil }, nil
}

func (f *fixture) Snapshot(context.Context, bool) inventory.Snapshot         { return f.s }
func (f *fixture) GPT(context.Context, inventory.Resource) (ext4.GPT, error) { return f.table, nil }
func (f *fixture) RunBlock(context.Context, string, string, ext4.BlockIntent, ...string) error {
	f.writes++
	return errors.New("unexpected write")
}
func (f *fixture) ClearHeader(context.Context, ext4.BlockIntent) error {
	f.writes++
	return errors.New("unexpected write")
}
func (f *fixture) ClearLayoutRange(context.Context, ext4.LayoutRangeClear) error {
	f.writes++
	return errors.New("unexpected write")
}
func (*fixture) ValidateFormat(context.Context, uint64) error       { return nil }
func (*fixture) CheckMount(context.Context, ext4.MountIntent) error { return nil }
func (f *fixture) Fstab(context.Context, string, string, bool) error {
	f.writes++
	return errors.New("unexpected write")
}
func pointer(v string) *string { return &v }
func setup(t *testing.T, sector uint64) (*Service, *fixture) {
	t.Helper()
	f := &fixture{s: inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{{ID: "disk", Kind: "disk", Name: "test-disk", CurrentPath: "/dev/test-disk", Identity: inventory.Identity{Reliable: true, Key: "serial:purpose"}, ReadState: inventory.Fresh, Revision: "disk-v1", Capacity: inventory.Capacity{BlockBytes: pointer("1073741824")}, Details: map[string]string{"majorMinor": "7:1", "logicalSectorBytes": fmt.Sprint(sector), "holdersState": "fresh"}}}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications", "ranges:disk"} {
		f.s.Sources = append(f.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	for _, id := range []string{"partition", "ext4", "mount", "ext4-mount", "persistent-mount"} {
		f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: id, State: "ready"})
	}
	f.s.UsageFacts = []inventory.UsageFact{}
	f.s.UsageRevision = inventory.UsageRevision(f.s.UsageFacts)
	return New(f, execution.New(f, t.TempDir()), f, nil, nil), f
}
func filesDraft() Draft {
	return Draft{Kind: "prepare-purpose-layout", ResourceID: "disk", MountPoint: "/mnt/files", Uses: []Use{{Purpose: "files", Remaining: true}}}
}
func scoped(f *fixture, sector uint64) {
	total := uint64(1073741824) / sector
	entrySectors := uint64(16384) / sector
	f.table = ext4.GPT{DiskGUID: "stable", Sector: sector, Total: total, First: 2 + entrySectors, Last: total - 2 - entrySectors, EntryStart: 2, BackupEntries: total - 1 - entrySectors, Count: 128, EntrySize: 128, Entries: make([]byte, 16384), Digest: "table-1"}
	for _, spec := range []struct {
		n          uint32
		start, end uint64
	}{{1, 1048576 / sector, 33554432/sector - 1}, {3, 67108864 / sector, 1006632960/sector - 1}, {4, 1006632960 / sector, total - 2049}} {
		e := f.table.Entries[(spec.n-1)*128 : spec.n*128]
		e[0] = 1
		e[16] = byte(spec.n)
		binary.LittleEndian.PutUint64(e[32:40], spec.start)
		binary.LittleEndian.PutUint64(e[40:48], spec.end)
	}
	parts, _ := f.table.Partitions()
	f.s.Resources[0].PartitionTable = "gpt"
	for _, p := range parts {
		length := p.Bounds.End - p.Bounds.Start + 1
		r := inventory.Resource{ID: fmt.Sprint("part", p.Number), Kind: "partition", Name: fmt.Sprint("p", p.Number), Parents: []string{"disk"}, CurrentPath: fmt.Sprint("/dev/test-disk", p.Number), Identity: inventory.Identity{Key: "part:" + p.UUID, UUID: p.UUID, Reliable: true}, ReadState: inventory.Fresh, Revision: fmt.Sprint("part-v", p.Number), Capacity: inventory.Capacity{BlockBytes: pointer(fmt.Sprint(length * sector))}, Extent: &inventory.Extent{StartSector: fmt.Sprint(p.Bounds.Start), LengthSectors: fmt.Sprint(length), LogicalSectorBytes: fmt.Sprint(sector)}, Details: map[string]string{"logicalSectorBytes": fmt.Sprint(sector), "kernelRangeState": "fresh", "kernelStart512": fmt.Sprint(p.Bounds.Start * sector / 512), "kernelLength512": fmt.Sprint(length * sector / 512), "partitionNumber": fmt.Sprint(p.Number), "holdersState": "fresh"}}
		f.s.Resources = append(f.s.Resources, r)
	}
}
func TestFilesOnlyLayoutIsIndependentFromLVMAndPreciselyAligned(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		t.Run(fmt.Sprint(sector), func(t *testing.T) {
			m, f := setup(t, sector)
			view, err := m.Preflight(context.Background(), filesDraft(), true)
			if err != nil {
				t.Fatal(err)
			}
			if view.Plan == nil || len(view.BlockedReasons) != 0 || len(view.Parts) != 1 || view.Parts[0].Bytes != 1022*alignment || view.Parts[0].Bounds.Start*sector != alignment || len(view.Metadata) != 2 || f.writes != 0 {
				t.Fatalf("bad plan: %+v", view)
			}
			if slicesContains(view.Plan.Request.Capabilities, "lvm") {
				t.Fatal("ordinary files require LVM")
			}
		})
	}
}
func slicesContains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}
func TestScopedPlanPreservesOutsideEntriesAndUsesLowestAvailableSlot(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		t.Run(fmt.Sprint(sector), func(t *testing.T) {
			m, f := setup(t, sector)
			scoped(f, sector)
			draft := filesDraft()
			draft.ResourceID = "part3"
			p, view, err := m.compile(context.Background(), f.s, draft, true)
			if err != nil {
				t.Fatal(err)
			}
			if p.ReplacedNumber != 3 || len(view.Preserved) != 2 || p.Parts[0].Number != 2 || p.Parts[0].Bounds != p.Clear {
				t.Fatalf("wrong selected replacement %+v %+v", p, view)
			}
			after := f.table
			after.Entries = append([]byte(nil), f.table.Entries...)
			after.Entries[3*128+56] = 1
			if p.Before.Retained(after, []uint32{2, 3}) == nil {
				t.Fatal("tail entry silently changed")
			}
		})
	}
}
func TestBlockedPoolPreviewCannotDisguiseProtectedSource(t *testing.T) {
	m, f := setup(t, 512)
	draft := filesDraft()
	draft.Uses = []Use{{Purpose: "apps", Remaining: true}}
	draft.MountPoint = ""
	view, err := m.Preflight(context.Background(), draft, true)
	if err != nil || view.Plan != nil || len(view.BlockedReasons) == 0 || len(view.Parts) != 1 || f.writes != 0 {
		t.Fatal(view, err)
	}
	f.s.Resources[0].Protected = true
	if _, err = m.Preflight(context.Background(), draft, true); err == nil || !strings.Contains(err.Error(), "SYSTEM_PROTECTED") {
		t.Fatal("missing tools hid system protection", err)
	}
}
func TestRejectsAmbiguousAllocationUsageAndPermissionWithoutWrites(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Draft, *fixture)
		code   string
	}{
		{"duplicate", func(d *Draft, _ *fixture) { d.Uses = append(d.Uses, d.Uses[0]) }, "TEMPLATE"},
		{"remaining-order", func(d *Draft, _ *fixture) { d.Uses = append(d.Uses, Use{Purpose: "apps", Bytes: "268435456"}) }, "REMAINING_LAST"},
		{"alignment", func(d *Draft, _ *fixture) { d.Uses = []Use{{Purpose: "files", Bytes: "16777217"}} }, "ALLOCATION_INVALID"},
		{"unknown-usage", func(_ *Draft, f *fixture) { f.s.UsageRevision = "" }, "USAGE_UNKNOWN"},
		{"configured-app", func(_ *Draft, f *fixture) {
			f.s.UsageFacts = []inventory.UsageFact{{Kind: "app", App: "docker", Path: "/mnt/files/docker"}}
			f.s.UsageRevision = inventory.UsageRevision(f.s.UsageFacts)
		}, "APPLICATION_PATH"},
		{"device-fstab", func(_ *Draft, f *fixture) {
			f.s.UsageFacts = []inventory.UsageFact{{Kind: "fstab", Device: "/dev/test-disk", Target: "/mnt/old"}}
			f.s.UsageRevision = inventory.UsageRevision(f.s.UsageFacts)
		}, "DEVICE_MOUNT_REFERENCE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, f := setup(t, 512)
			d := filesDraft()
			test.change(&d, f)
			if _, err := m.Preflight(context.Background(), d, true); err == nil || !strings.Contains(err.Error(), test.code) {
				t.Fatal(err)
			}
			if f.writes != 0 {
				t.Fatal("preflight wrote")
			}
		})
	}
	m, f := setup(t, 512)
	if _, err := m.Preflight(context.Background(), filesDraft(), false); err == nil || f.writes != 0 {
		t.Fatal(err)
	}
}
func TestTransitionCheckRejectsNewUsageGeometryAndUnknownCreatedChild(t *testing.T) {
	for _, change := range []func(*fixture){
		func(f *fixture) {
			f.s.UsageFacts = append(f.s.UsageFacts, inventory.UsageFact{Kind: "app", Path: "/mnt/new"})
			f.s.UsageRevision = inventory.UsageRevision(f.s.UsageFacts)
		},
		func(f *fixture) { f.s.Resources[0].Capacity.BlockBytes = pointer("2147483648") },
		func(f *fixture) {
			f.s.Resources = append(f.s.Resources, inventory.Resource{ID: "unknown-child", Kind: "lv", Parents: []string{"part3"}, Revision: "external"})
		},
	} {
		m, f := setup(t, 512)
		scoped(f, 512)
		d := filesDraft()
		d.ResourceID = "part3"
		p, _, err := m.compile(context.Background(), f.s, d, true)
		if err != nil {
			t.Fatal(err)
		}
		r, _ := f.s.Resource("part3")
		w := layoutRun{service: m, p: p, table: f.table, started: true, blocks: map[uint32]inventory.Resource{3: r}, known: map[uint32]string{3: staticSubtree(f.s, r.ID)}, usage: p.UsageRevision}
		if _, err = w.snapshot(context.Background()); err != nil {
			t.Fatal(err)
		}
		change(f)
		if _, err = w.snapshot(context.Background()); err == nil {
			t.Fatal("external change accepted")
		}
	}
}
func TestClearCapacityStringsRemainExactBeyondJavascriptIntegerRange(t *testing.T) {
	value := strconv.FormatUint(9007199254740993, 10)
	if n, err := number(value); err != nil || n != 9007199254740993 {
		t.Fatal(n, err)
	}
	for _, s := range []string{"01", "-1", "1.0", "18446744073709551616"} {
		if _, err := number(s); err == nil {
			t.Fatal(s)
		}
	}
}

func TestQualifiedScopeRemainsUsableBesideProtectedSystemReplica(t *testing.T) {
	m, f := setup(t, 4096)
	scoped(f, 4096)
	f.s.Resources[0].Protected = true
	f.s.Resources[1].Protected = true
	d := filesDraft()
	d.ResourceID = "part3"
	if _, _, err := m.compile(context.Background(), f.s, d, true); err != nil {
		t.Fatal("safe sibling range forced to clear parent", err)
	}
	d.ResourceID = "disk"
	if _, _, err := m.compile(context.Background(), f.s, d, true); err == nil {
		t.Fatal("whole protected parent accepted")
	}
}

func TestWholeDiskTransitionNeverHidesNewParentUsageOrUnknownChildren(t *testing.T) {
	for _, change := range []func(*fixture){
		func(f *fixture) {
			f.s.Resources[0].Consumers = []inventory.Consumer{{ID: "holder:dm-external", Purpose: "external holder"}}
		},
		func(f *fixture) {
			f.s.Resources = append(f.s.Resources, inventory.Resource{ID: "unexpected-lv", Kind: "lv", Parents: []string{"disk"}, ReadState: inventory.Fresh, Revision: "external"})
		},
	} {
		m, f := setup(t, 512)
		p, _, err := m.compile(context.Background(), f.s, filesDraft(), true)
		if err != nil {
			t.Fatal(err)
		}
		scoped(f, 512)
		f.s.Resources = f.s.Resources[:1]
		clear(f.table.Entries)
		f.table.Digest = "empty-after-reset"
		f.s.Resources[0].Revision = "new-gpt"
		w := layoutRun{service: m, p: p, table: f.table, started: true, blocks: map[uint32]inventory.Resource{}, known: map[uint32]string{}, usage: p.UsageRevision}
		if _, err = w.snapshot(context.Background()); err != nil {
			t.Fatal("normal own empty GPT transition rejected", err)
		}
		change(f)
		if _, err = w.snapshot(context.Background()); err == nil {
			t.Fatal("whole-disk projection hid an external dependency")
		}
	}
}
