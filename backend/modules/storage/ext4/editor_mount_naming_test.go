package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Exercise the homepage call chain: name a real free range, then submit that
// name to the editor. Existing mounted siblings must survive both reads.
func TestRecommendedMountForFreeRangeMatchesNextEditorPartition(t *testing.T) {
	for _, test := range []struct {
		name, disk, expectedSource string
		used                       []uint32
		next                       uint32
		sector                     uint64
	}{
		{"second-successor", "/dev/sdb", "/dev/sdb3", []uint32{1, 2}, 3, 512},
		{"reuse-GPT-hole", "/dev/sdb", "/dev/sdb2", []uint32{1, 3}, 2, 512},
		{"NVMe", "/dev/nvme0n1", "/dev/nvme0n1p3", []uint32{1, 2}, 3, 512},
		{"MMC", "/dev/mmcblk0", "/dev/mmcblk0p3", []uint32{1, 2}, 3, 512},
		{"4K", "/dev/sdb", "/dev/sdb3", []uint32{1, 2}, 3, 4096},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			r, p, service, _, _ := batchEditorFixture(t, test.sector)
			r.s.Resources[0].CurrentPath = test.disk
			grain := uint64(4*1024*1024) / test.sector
			partSectors := uint64(16*1024*1024) / test.sector
			for index, n := range test.used {
				bounds := Bounds{grain + uint64(index)*partSectors, grain + uint64(index+1)*partSectors - 1}
				p.parts[n] = bounds
				bytes := "16777216"
				id := fmt.Sprint("old-", n)
				source := plannedSource(Operation{Kind: "create-ext4-in-range", Parent: r.s.Resources[0], Number: n})
				mount := fmt.Sprint("/mnt/backend-", n)
				if index == 0 {
					mount = "/mnt/backend-0" // the erroneously recommended whole-disk path is occupied
				}
				r.s.Resources = append(r.s.Resources,
					inventory.Resource{ID: id, Kind: "partition", CurrentPath: source, Parents: []string{"disk"},
						ReadState: inventory.Fresh, Identity: inventory.Identity{Key: id, UUID: fmt.Sprintf("%08x-0000-0000-0000-000000000000", n), Reliable: true},
						Capacity: inventory.Capacity{BlockBytes: &bytes}, Extent: ptrExtent(extent(bounds, test.sector)),
						Details: map[string]string{"partitionNumber": fmt.Sprint(n), "logicalSectorBytes": fmt.Sprint(test.sector), "holdersState": "fresh", "majorMinor": fmt.Sprint("7:", n), "kernelRangeState": "fresh", "kernelStart512": fmt.Sprint(bounds.Start * test.sector / 512), "kernelLength512": "32768"}},
					inventory.Resource{ID: "fs-" + id, Kind: "filesystem", CurrentPath: source, Parents: []string{id},
						Filesystem: "ext4", ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: "fs-" + id, Reliable: true}, Mounts: []string{mount}})
			}
			p.freeRanges()
			var free inventory.Resource
			for _, resource := range r.s.Resources {
				if resource.Kind != "unallocated-range" {
					continue
				}
				available, _ := quantity(resource.Capacity.BlockBytes)
				selected, _ := quantity(free.Capacity.BlockBytes)
				if available > selected {
					free = resource
				}
			}
			// Inventory ranges intentionally carry the existing disk path, not a
			// fabricated future kernel resource or frontend-selected slot number.
			for i := range r.s.Resources {
				if r.s.Resources[i].ID == free.ID {
					r.s.Resources[i].CurrentPath = test.disk
				}
			}
			wantSource := test.expectedSource
			wantMount := fmt.Sprint("/mnt/backend-", test.next)
			var namedSource string
			service.SetMountNamer(func(_ context.Context, source string) (string, error) {
				namedSource = source
				if source == wantSource {
					return wantMount, nil
				}
				return "/mnt/backend-0", nil
			})
			before, _ := json.Marshal(r.s)
			name, err := service.RecommendedMount(ctx, free.ID)
			if err != nil {
				t.Fatal(err)
			}
			ready, err := service.InspectEditor(ctx, EditorScope{DiskID: "disk", RangeID: free.ID}, true)
			if err != nil || ready.Ready == nil {
				t.Fatal("readiness", err)
			}
			start, _ := integer(free.Extent.StartSector)
			start = (start + grain - 1) / grain * grain
			preview, err := service.PreflightEditor(ctx, *ready.Ready, []EditorDraft{{ID: "next", Kind: "create", StartSector: fmt.Sprint(start), Bytes: "16777216", AlignmentMiB: 4, MountPoint: name}}, true)
			if err != nil {
				t.Fatalf("recommended %s for %s cannot be used by the next editor operation: %v", name, namedSource, err)
			}
			if namedSource != wantSource || name != wantMount || preview.Operations[0].ExpectedPath != namedSource {
				t.Fatal("name and actual planned partition disagree", namedSource, name, preview.Operations)
			}
			if _, err = service.PreflightEditor(ctx, *ready.Ready, []EditorDraft{{ID: "busy", Kind: "create", StartSector: fmt.Sprint(start), Bytes: "16777216", AlignmentMiB: 4, MountPoint: "/mnt/backend-0"}}, true); err == nil || !strings.Contains(err.Error(), "MOUNT_TARGET_BUSY") {
				t.Fatal("explicit occupied directory must still be rejected", err)
			}
			after, _ := json.Marshal(r.s)
			if string(before) != string(after) || len(p.calls) != 0 {
				t.Fatal("recommendation/preflight wrote or changed existing mounts", p.calls)
			}
		})
	}
}

func TestRecommendedMountDistinguishesEmptyDiskFromWholeDiskFilesystem(t *testing.T) {
	for _, hasFilesystem := range []bool{false, true} {
		t.Run(fmt.Sprint("filesystem-", hasFilesystem), func(t *testing.T) {
			r, _, service, _, _ := batchEditorFixture(t, 512)
			if hasFilesystem {
				r.s.Resources[0].Filesystem = "ext4"
			}
			var source string
			service.SetMountNamer(func(_ context.Context, path string) (string, error) {
				source = path
				return "/mnt/" + filepath.Base(path), nil
			})
			if _, err := service.RecommendedMount(context.Background(), "disk"); err != nil {
				t.Fatal(err)
			}
			want := r.s.Resources[0].CurrentPath
			if !hasFilesystem {
				want += "1"
			}
			if source != want {
				t.Fatal("wrong naming source", source, want)
			}
		})
	}
}

func TestRecommendedMountCannotInventAnUnknownRangeParent(t *testing.T) {
	r, _, service, _, _ := batchEditorFixture(t, 512)
	for i := range r.s.Resources {
		if r.s.Resources[i].Kind == "unallocated-range" {
			r.s.Resources[i].Parents = []string{"missing"}
			_, err := service.RecommendedMount(context.Background(), r.s.Resources[i].ID)
			if err == nil || !strings.Contains(err.Error(), "SOURCE_UNKNOWN") {
				t.Fatal("unknown parent got a directory", err)
			}
			return
		}
	}
	t.Fatal("missing range fixture")
}

func TestRecommendedMountRejectsFilesystemWithoutParentBinding(t *testing.T) {
	r, p := noSerialFixture()
	r.s.Resources[2].Parents = nil
	service := New(r, nil, p)
	called := false
	service.SetMountNamer(func(context.Context, string) (string, error) {
		called = true
		return "/mnt/should-not-be-named", nil
	})
	path, err := service.RecommendedMount(context.Background(), r.s.Resources[2].ID)
	if err == nil || err.Error() != "FILESYSTEM_SOURCE_UNKNOWN" || path != "" || called || len(p.calls) != 0 {
		t.Fatal("unbound filesystem named", path, err, called, p.calls)
	}
}

func TestRecommendedMountRejectsUnverifiedRangeSourcesBeforeNaming(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*inventory.Snapshot, int)
	}{
		{"missing-target", func(s *inventory.Snapshot, i int) { s.Resources[i].ID = "different" }},
		{"stale-target", func(s *inventory.Snapshot, i int) { s.Resources[i].ReadState = inventory.Stale }},
		{"no-parent", func(s *inventory.Snapshot, i int) { s.Resources[i].Parents = nil }},
		{"multiple-parents", func(s *inventory.Snapshot, i int) { s.Resources[i].Parents = []string{"disk", "other"} }},
		{"wrong-parent-kind", func(s *inventory.Snapshot, _ int) { s.Resources[0].Kind = "partition" }},
		{"stale-parent", func(s *inventory.Snapshot, _ int) { s.Resources[0].ReadState = inventory.Stale }},
		{"unreliable-parent", func(s *inventory.Snapshot, _ int) { s.Resources[0].Identity.Reliable = false }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, p, service, _, _ := batchEditorFixture(t, 512)
			index := -1
			for i, resource := range r.s.Resources {
				if resource.Kind == "unallocated-range" {
					index = i
					break
				}
			}
			if index < 0 {
				t.Fatal("missing range fixture")
			}
			id := r.s.Resources[index].ID
			test.change(&r.s, index)
			called := false
			service.SetMountNamer(func(context.Context, string) (string, error) {
				called = true
				return "/mnt/should-not-be-named", nil
			})
			path, err := service.RecommendedMount(context.Background(), id)
			if err == nil || err.Error() != "SOURCE_UNKNOWN" || path != "" || called || len(p.calls) != 0 {
				t.Fatal("unverified source reached naming or returned a fallback", path, err, called, p.calls)
			}
		})
	}
}

// Faults are injected through the same Provider interface used by production.
// These tables are deliberately returned by the provider, not parsed from an
// invalid byte image, so each case isolates the allocation boundary itself.
type mountNamingTableProvider struct {
	Provider
	table GPT
	err   error
}

func (p mountNamingTableProvider) GPT(context.Context, inventory.Resource) (GPT, error) {
	return p.table, p.err
}

func TestRecommendedMountStopsOnTableFailureOrExhaustion(t *testing.T) {
	readError := errors.New("GPT_READ_FAILED")
	for _, test := range []struct {
		name      string
		count     uint32
		occupied  uint32
		readError error
		wantError string
	}{
		{"read-failed", 128, 0, readError, "GPT_READ_FAILED"},
		{"all-slots-used", 128, 128, nil, "GPT_TABLE_FULL"},
		{"beyond-editor-limit", 256, 128, nil, "GPT_TABLE_FULL"},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, p, service, _, _ := batchEditorFixture(t, 512)
			table := GPT{Count: test.count, EntrySize: 128, Entries: make([]byte, int(test.count)*128)}
			for n := uint32(1); n <= test.occupied; n++ {
				table.entry(n)[0] = 1
			}
			service.provider = mountNamingTableProvider{Provider: p, table: table, err: test.readError}
			called := false
			service.SetMountNamer(func(context.Context, string) (string, error) {
				called = true
				return "/mnt/should-not-be-named", nil
			})
			before, _ := json.Marshal(r.s)
			path, err := service.RecommendedMount(context.Background(), "disk")
			if err == nil || err.Error() != test.wantError || path != "" || called || len(p.calls) != 0 {
				t.Fatal("table failure did not stop recommendation", path, err, called, p.calls)
			}
			if test.readError != nil && !errors.Is(err, test.readError) {
				t.Fatal("provider error lost", err)
			}
			after, _ := json.Marshal(r.s)
			if string(before) != string(after) {
				t.Fatal("recommendation mutated the source")
			}
		})
	}
}

func TestRecommendedMountRequiresVerifiedBlankDisk(t *testing.T) {
	r, p, service, _, _ := batchEditorFixture(t, 512)
	r.s.Resources[0].PartitionTable = ""
	called := false
	service.SetMountNamer(func(context.Context, string) (string, error) {
		called = true
		return "/mnt/should-not-be-named", nil
	})
	path, err := service.RecommendedMount(context.Background(), "disk")
	if err == nil || err.Error() != "EDITOR_EMPTY_UNVERIFIED" || path != "" || called || len(p.calls) != 0 {
		t.Fatal("blank field mistaken for verified empty disk", path, err, called, p.calls)
	}
}

func TestRecommendedMountForVerifiedBlankDiskDoesNotInitializeIt(t *testing.T) {
	r, p := fixture()
	service := New(r, nil, blankEditorProvider{&editorProvider{fakeProvider: p}})
	service.SetMountNamer(func(_ context.Context, source string) (string, error) {
		if source != "/dev/testdisk1" {
			t.Fatal("blank disk must recommend the first planned partition", source)
		}
		return "/mnt/first-partition", nil
	})
	before, _ := json.Marshal(r.s)
	path, err := service.RecommendedMount(context.Background(), "disk")
	if err != nil || path != "/mnt/first-partition" || len(p.calls) != 0 {
		t.Fatal(path, err, p.calls)
	}
	after, _ := json.Marshal(r.s)
	if string(before) != string(after) || r.s.Resources[0].PartitionTable != "" || len(p.parts) != 0 {
		t.Fatal("recommendation initialized the blank disk")
	}
}

func TestRecommendedMountSharesNamingAcrossHardwareAndBootScopedIdentity(t *testing.T) {
	for _, identity := range []inventory.Identity{
		{Key: "serial:unique", Scope: "hardware", Reliable: true},
		{Key: "boot:f3429b87-f81b-4f98-92fa-38b52981b6de:17:7:0", Scope: "boot", BootID: "f3429b87-f81b-4f98-92fa-38b52981b6de", DiskSequence: "17", Reliable: true},
	} {
		t.Run(identity.Scope, func(t *testing.T) {
			r, p, service, _, _ := batchEditorFixture(t, 512)
			r.s.Resources[0].Identity = identity
			service.SetMountNamer(func(_ context.Context, source string) (string, error) {
				if source != "/dev/testdisk1" {
					t.Fatal("identity mode changed the naming rule", source)
				}
				return "/mnt/same-rule", nil
			})
			path, err := service.RecommendedMount(context.Background(), "disk")
			if err != nil || path != "/mnt/same-rule" || len(p.calls) != 0 {
				t.Fatal(path, err, p.calls)
			}
		})
	}
}

func TestRecommendedMountValidatesNamerResults(t *testing.T) {
	namingError := errors.New("NAMING_FAILED")
	for _, test := range []struct {
		name, returned, want, errorCode string
		err                             error
		missing                         bool
	}{
		{name: "missing", missing: true, errorCode: "MOUNT_NAME_UNAVAILABLE"},
		{name: "failed", returned: "/mnt/do-not-use", err: namingError, errorCode: "NAMING_FAILED"},
		{name: "empty", errorCode: "MOUNT_PATH_INVALID"},
		{name: "relative", returned: "volume", errorCode: "MOUNT_PATH_INVALID"},
		{name: "mnt-root", returned: "/mnt/", errorCode: "MOUNT_PATH_INVALID"},
		{name: "outside-mnt", returned: "/etc/volume", errorCode: "MOUNT_PATH_INVALID"},
		{name: "trim-whitespace", returned: " \n/mnt/volume\t", want: "/mnt/volume"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, p, service, _, _ := batchEditorFixture(t, 512)
			if test.missing {
				service.SetMountNamer(nil)
			} else {
				service.SetMountNamer(func(context.Context, string) (string, error) { return test.returned, test.err })
			}
			path, err := service.RecommendedMount(context.Background(), "disk")
			if test.errorCode != "" {
				if err == nil || !strings.HasPrefix(err.Error(), test.errorCode) || path != "" {
					t.Fatal("bad name returned as a recommendation", path, err)
				}
			} else if err != nil || path != test.want {
				t.Fatal(path, err)
			}
			if test.err != nil && !errors.Is(err, test.err) {
				t.Fatal("naming error lost", err)
			}
			if len(p.calls) != 0 {
				t.Fatal("naming wrote", p.calls)
			}
		})
	}
}
