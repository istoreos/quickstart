package ext4

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type layoutProvider struct {
	*editorProvider
	fail                   string
	wrongNode              bool
	omitResidualFilesystem bool
	unexpectedAfterClear   *EditorResidual
	residuals              map[Bounds]EditorResidual
	removedResiduals       map[Bounds]EditorResidual
	names                  map[uint32]string
}

func (p *layoutProvider) GPT(_ context.Context, _ inventory.Resource) (GPT, error) {
	size, _ := integer(*p.reader.s.Resources[0].Capacity.BlockBytes)
	image := gptImage(p.sector, size, p.parts)
	for number, name := range p.names {
		for _, offset := range []int64{int64(2 * p.sector), int64(size - p.sector - 16384)} {
			entries := image.segments[offset]
			entry := entries[int(number-1)*128 : int(number)*128]
			clear(entry[56:128])
			for i, code := range utf16.Encode([]rune(name)) {
				binary.LittleEndian.PutUint16(entry[56+i*2:], code)
			}
		}
	}
	if len(p.names) > 0 {
		crc := crc32.ChecksumIEEE(image.segments[int64(2*p.sector)])
		for _, offset := range []int64{int64(p.sector), int64(size - p.sector)} {
			header := image.segments[offset]
			binary.LittleEndian.PutUint32(header[88:92], crc)
			clear(header[16:20])
			binary.LittleEndian.PutUint32(header[16:20], crc32.ChecksumIEEE(header[:92]))
		}
	}
	return readGPT(image, p.sector, size)
}

func (p *layoutProvider) EditorResiduals(_ context.Context, _ inventory.Resource, bounds []Bounds) ([]EditorResidual, error) {
	result := []EditorResidual{}
	for _, bound := range bounds {
		if residual, ok := p.residuals[bound]; ok {
			result = append(result, residual)
		}
	}
	return result, nil
}

func (p *layoutProvider) BeginEditor(ctx context.Context, _ string, names []string) (context.Context, func() error, error) {
	return ctx, func() error { return nil }, nil
}
func (p *layoutProvider) ClearEditorRange(ctx context.Context, intent EditorRangeClear) error {
	p.calls = append(p.calls, "clear-range "+fmt.Sprint(intent.Bounds.Start)+"-"+fmt.Sprint(intent.Bounds.End))
	table, err := p.GPT(ctx, intent.Disk)
	if err != nil || table.Digest != intent.GPTDigest {
		return errors.New("EDITOR_RANGE_CLEAR_GPT_CHANGED")
	}
	for _, part := range p.parts {
		if overlaps(part, intent.Bounds) {
			return errors.New("EDITOR_RANGE_CLEAR_PARTITION_OVERLAP")
		}
	}
	residual, found := p.residuals[intent.Bounds]
	if !found {
		residual, found = p.removedResiduals[intent.Bounds]
	}
	if found != (intent.Expected != nil) || found && (residual.Filesystem != intent.Expected.Filesystem || !strings.EqualFold(residual.UUID, intent.Expected.UUID)) {
		return errors.New("EDITOR_RANGE_CLEAR_SIGNATURE_CHANGED")
	}
	delete(p.residuals, intent.Bounds)
	delete(p.removedResiduals, intent.Bounds)
	return nil
}
func (p *layoutProvider) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	call := tool + " " + strings.Join(args, " ")
	p.calls = append(p.calls, call)
	if p.fail != "" && strings.Contains(call, p.fail) {
		return errors.New("injected " + p.fail)
	}
	r := p.reader
	r.mu.Lock()
	defer r.mu.Unlock()
	if tool == "parted" {
		if strings.Contains(call, " rm ") {
			n, _ := strconv.ParseUint(args[len(args)-1], 10, 32)
			removed := ""
			for _, r := range r.s.Resources {
				if r.Kind == "partition" && r.Details["partitionNumber"] == fmt.Sprint(n) {
					removed = r.ID
					if r.Filesystem != "" && r.Details["filesystemUUID"] != "" {
						if p.removedResiduals == nil {
							p.removedResiduals = map[Bounds]EditorResidual{}
						}
						bound := p.parts[uint32(n)]
						p.removedResiduals[bound] = EditorResidual{Bounds: bound, Filesystem: r.Filesystem, UUID: r.Details["filesystemUUID"]}
					}
				}
			}
			delete(p.parts, uint32(n))
			out := []inventory.Resource{}
			for _, r := range r.s.Resources {
				if r.ID != removed && !(len(r.Parents) == 1 && r.Parents[0] == removed) {
					out = append(out, r)
				}
			}
			r.s.Resources = out
		} else if strings.Contains(call, " mkpart ") {
			start, _ := integer(strings.TrimSuffix(args[len(args)-2], "s"))
			end, _ := integer(strings.TrimSuffix(args[len(args)-1], "s"))
			n := uint32(1)
			for {
				if _, ok := p.parts[n]; !ok {
					break
				}
				n++
			}
			p.parts[n] = Bounds{start, end}
			path := fmt.Sprint("/dev/testdisk", n)
			if p.wrongNode {
				path = "/dev/wrong"
			}
			bytes := fmt.Sprint((end - start + 1) * p.sector)
			part := inventory.Resource{ID: fmt.Sprint("created-", n), Kind: "partition", Name: fmt.Sprint("testdisk", n), CurrentPath: path, Parents: []string{"disk"}, ReadState: inventory.Fresh, Revision: fmt.Sprint("created-v1-", n), Identity: inventory.Identity{Key: fmt.Sprint("part-", n), UUID: fmt.Sprintf("%08x-0000-0000-0000-000000000000", n), Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &bytes}, Extent: ptrExtent(extent(Bounds{start, end}, p.sector)), Details: map[string]string{"majorMinor": fmt.Sprint("7:", n), "logicalSectorBytes": fmt.Sprint(p.sector), "partitionNumber": fmt.Sprint(n), "holdersState": "fresh", "kernelRangeState": "fresh", "kernelStart512": fmt.Sprint(start * p.sector / 512), "kernelLength512": fmt.Sprint((end - start + 1) * p.sector / 512)}}
			r.s.Resources = append(r.s.Resources, part)
			residual, ok := p.residuals[Bounds{start, end}]
			if p.unexpectedAfterClear != nil && p.unexpectedAfterClear.Bounds == (Bounds{start, end}) {
				residual, ok = *p.unexpectedAfterClear, true
			}
			if ok {
				part.Filesystem = residual.Filesystem
				part.Details["filesystemUUID"] = residual.UUID
				r.s.Resources[len(r.s.Resources)-1] = part
				if !p.omitResidualFilesystem {
					r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "residual-" + fmt.Sprint(n), Kind: "filesystem", Name: residual.Filesystem, Filesystem: residual.Filesystem, CurrentPath: path, Parents: []string{part.ID}, Identity: inventory.Identity{Key: part.Identity.Key, UUID: residual.UUID, Reliable: true}, ReadState: inventory.Fresh, Revision: residual.UUID})
				}
			}
		} else if strings.Contains(call, "mklabel") {
			r.s.Resources[0].PartitionTable = "gpt"
			r.s.Resources[0].Revision = "disk-gpt"
		}
		p.freeRanges()
	} else if tool == "clear-btrfs" {
		if intent.Source.Filesystem != "btrfs" || intent.ClearFilesystemUUID == "" {
			return errors.New("unverified Btrfs clear")
		}
		out := make([]inventory.Resource, 0, len(r.s.Resources))
		for _, resource := range r.s.Resources {
			if resource.Kind == "filesystem" && len(resource.Parents) == 1 && resource.Parents[0] == intent.Source.ID {
				if resource.Identity.UUID != intent.ClearFilesystemUUID {
					return errors.New("Btrfs UUID changed")
				}
				continue
			}
			if resource.ID == intent.Source.ID {
				resource.Filesystem = ""
				delete(resource.Details, "filesystemUUID")
				resource.Revision = "cleared-btrfs"
			}
			out = append(out, resource)
		}
		r.s.Resources = out
	} else if tool == "mkfs.ext4" || tool == "mkfs.btrfs" || tool == "mkfs.exfat" || tool == "format-ntfs" {
		path := args[len(args)-1]
		uuid := ""
		for i, arg := range args {
			if arg == "-U" {
				uuid = args[i+1]
			}
		}
		filesystem := "ext4"
		if tool == "mkfs.btrfs" {
			filesystem = "btrfs"
		} else if tool == "mkfs.exfat" {
			filesystem = "exfat"
			serial := strings.ToUpper(strings.TrimPrefix(args[len(args)-2], "0x"))
			uuid = serial[:4] + "-" + serial[4:]
		} else if tool == "format-ntfs" {
			filesystem = "ntfs"
			uuid = args[0]
		}
		var block inventory.Resource
		for i := range r.s.Resources {
			if r.s.Resources[i].Kind == "partition" && r.s.Resources[i].CurrentPath == path {
				b := &r.s.Resources[i]
				b.Filesystem = filesystem
				b.Revision = "formatted-" + uuid
				b.Details["filesystemUUID"] = uuid
				block = *b
			}
		}
		out := []inventory.Resource{}
		for _, r := range r.s.Resources {
			if !(r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == block.ID) {
				out = append(out, r)
			}
		}
		out = append(out, inventory.Resource{ID: "fs:" + uuid, Kind: "filesystem", Name: filesystem, Filesystem: filesystem, CurrentPath: path, Parents: []string{block.ID}, Identity: inventory.Identity{Key: block.Identity.Key, UUID: uuid, Reliable: true}, ReadState: inventory.Fresh, Revision: uuid})
		r.s.Resources = out
	} else if tool == "gpt-name" {
		number, _ := strconv.ParseUint(args[0], 10, 32)
		if p.names == nil {
			p.names = map[uint32]string{}
		}
		p.names[uint32(number)] = args[1]
		for i := range r.s.Resources {
			if r.s.Resources[i].Kind == "partition" && r.s.Resources[i].Details["partitionNumber"] == args[0] {
				r.s.Resources[i].Details["partitionName"] = args[1]
			}
		}
	}
	return nil
}
func (p *layoutProvider) freeRanges() {
	out := []inventory.Resource{}
	for _, r := range p.reader.s.Resources {
		if r.Kind != "unallocated-range" {
			out = append(out, r)
		}
	}
	bounds := []Bounds{}
	for _, b := range p.parts {
		bounds = append(bounds, b)
	}
	sort.Slice(bounds, func(i, j int) bool { return bounds[i].Start < bounds[j].Start })
	cursor := uint64(34)
	add := func(start, end uint64) {
		if end < start {
			return
		}
		bytes := fmt.Sprint((end - start + 1) * p.sector)
		out = append(out, inventory.Resource{ID: fmt.Sprintf("free:%d:%d", start, end), Kind: "unallocated-range", Name: "未分配", CurrentPath: "/dev/testdisk", Parents: []string{"disk"}, Identity: p.reader.s.Resources[0].Identity, ReadState: inventory.Fresh, Revision: fmt.Sprint(start, end), Extent: ptrExtent(extent(Bounds{start, end}, p.sector)), Capacity: inventory.Capacity{BlockBytes: &bytes}})
	}
	for _, b := range bounds {
		if b.Start > cursor {
			add(cursor, b.Start-1)
		}
		cursor = b.End + 1
	}
	bytes, _ := integer(*p.reader.s.Resources[0].Capacity.BlockBytes)
	add(cursor, bytes/p.sector-34)
	p.reader.s.Resources = out
}
func (p *layoutProvider) Fstab(ctx context.Context, uuid, path string, enabled bool) error {
	if err := p.fakeProvider.Fstab(ctx, uuid, path, enabled); err != nil {
		return err
	}
	if enabled {
		p.reader.mu.Lock()
		defer p.reader.mu.Unlock()
		p.reader.s.UsageFacts = append(p.reader.s.UsageFacts, inventory.UUIDMountUsage(uuid, path))
		p.reader.s.UsageRevision = inventory.UsageRevision(p.reader.s.UsageFacts)
	}
	return nil
}
func runFixture(t *testing.T) (*fakeReader, *layoutProvider, *Service, *execution.Manager) {
	r, p, _, tasks := editorFixture(t, false)
	r.s.UsageRevision = usageHash()
	lp := &layoutProvider{editorProvider: p}
	lp.freeRanges()
	s := New(r, tasks, lp)
	s.SetMountNamer(func(_ context.Context, path string) (string, error) { return "/mnt/" + filepath.Base(path), nil })
	return r, lp, s, tasks
}
func hostReserveFixture(t *testing.T) (*fakeReader, *layoutProvider, *Service, *execution.Manager) {
	r, provider, service, tasks := runFixture(t)
	size := "536870912"
	r.s.Resources[0].Capacity.BlockBytes = &size
	provider.freeRanges()
	return r, provider, service, tasks
}
func TestEditorHostReservationCreatesBlankPartitionOnly(t *testing.T) {
	r, p, service, tasks := hostReserveFixture(t)
	draft := EditorDraft{ID: "reserve", Kind: "create", Purpose: "host-reserve", StartSector: "204800", Bytes: "268435456", AlignmentMiB: 4}
	preview, err := service.PreflightEditor(context.Background(), editorPlan(t, service), []EditorDraft{draft}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.ApplyEditor(context.Background(), preview.Plan, "host-reserve-blank", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	created := false
	for _, resource := range r.s.Resources {
		if resource.Kind == "partition" && resource.Details["partitionName"] == "LightHost reserved" {
			created = resource.Filesystem == "" && resource.Details["pvUUID"] == "" && len(resource.Mounts) == 0
		}
	}
	if !created {
		t.Fatal("reservation was formatted, mounted or not named", r.s.Resources)
	}
	for _, call := range p.calls {
		if strings.Contains(call, "mkfs") || strings.Contains(call, "pvcreate") || strings.Contains(call, "incus") || strings.Contains(call, "lvm") {
			t.Fatal("reservation prepared owner storage", p.calls)
		}
	}
}
func TestEditorHostReservationRejectsResidualBeforeTableWrite(t *testing.T) {
	_, provider, service, _ := hostReserveFixture(t)
	provider.residuals = map[Bounds]EditorResidual{{Start: 204800, End: 729087}: {Bounds: Bounds{Start: 204800, End: 729087}, Filesystem: "ext4", UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}}
	draft := EditorDraft{ID: "reserve", Kind: "create", Purpose: "host-reserve", StartSector: "204800", Bytes: "268435456", AlignmentMiB: 4}
	_, err := service.PreflightEditor(context.Background(), editorPlan(t, service), []EditorDraft{draft}, true)
	if err == nil || !strings.Contains(err.Error(), "EDITOR_HOST_RESERVE_RESIDUAL") || len(provider.calls) != 0 {
		t.Fatal("old filesystem was accepted as an empty reservation", err, provider.calls)
	}
}
func TestEditorExecutesAllTableChangesThenAllFormatsThenMountsOnce(t *testing.T) {
	_, p, s, tasks := runFixture(t)
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), twoCreates(), true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-composed-success", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	lastTable, firstFormat, lastFormat, firstMount := -1, -1, -1, -1
	for i, call := range p.calls {
		if strings.HasPrefix(call, "parted ") {
			lastTable = i
		}
		if strings.HasPrefix(call, "mkfs.ext4 ") {
			if firstFormat < 0 {
				firstFormat = i
			}
			lastFormat = i
		}
		if call == "mount" && firstMount < 0 {
			firstMount = i
		}
	}
	if lastTable < 0 || firstFormat <= lastTable || firstMount <= lastFormat {
		t.Fatal(p.calls)
	}
	count := len(p.calls)
	retry, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-composed-success", preview.Confirmation, true, true, "")
	if err != nil || retry.ID != task.ID || len(p.calls) != count {
		t.Fatal("retry replayed", retry, err)
	}
}

func TestEditorBindsDisabledExt4JournalToReviewedPlanAndFormatCommand(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	drafts = drafts[:1]
	drafts[0].Filesystem = "ext4"
	drafts[0].Ext4Journal = boolPointer(false)
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Operations) != 1 || preview.Operations[0].Filesystem != "ext4" || preview.Operations[0].Ext4Journal {
		t.Fatalf("review did not bind disabled EXT4 journal: %#v", preview.Operations)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-ext4-no-journal", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	for _, call := range p.calls {
		if strings.HasPrefix(call, "mkfs.ext4 ") {
			if !strings.Contains(call, " -O ^has_journal ") {
				t.Fatalf("disabled journal was not applied: %q", call)
			}
			return
		}
	}
	t.Fatal("format command missing", p.calls)
}

func TestEditorFormatsReviewedBtrfsOnlyWhenRuntimeCapabilityIsReady(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	drafts = drafts[:1]
	drafts[0].Filesystem = "btrfs"
	drafts[0].Bytes = "125829120"
	if _, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true); err == nil || !strings.Contains(err.Error(), "EDITOR_FILESYSTEM_UNAVAILABLE") {
		t.Fatalf("missing Btrfs capability was accepted: %v", err)
	}
	p.reader.mu.Lock()
	p.reader.s.Capabilities = append(p.reader.s.Capabilities, inventory.Capability{Feature: "format:btrfs", State: "ready"})
	p.reader.mu.Unlock()
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Operations) != 1 || preview.Operations[0].Filesystem != "btrfs" || preview.Operations[0].FSUUID == "" {
		t.Fatalf("review did not bind Btrfs identity: %#v", preview.Operations)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-btrfs", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	if p.configuredFilesystem != "btrfs" {
		t.Fatalf("format-only Btrfs policy recorded the wrong filesystem: %q", p.configuredFilesystem)
	}
	for _, call := range p.calls {
		if strings.HasPrefix(call, "mkfs.btrfs -f -K -U ") {
			return
		}
	}
	t.Fatal("Btrfs format command missing", p.calls)
}

func TestEditorMountsReviewedBtrfsAndPersistsItsUUIDPolicy(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	drafts = drafts[:1]
	drafts[0].Filesystem = "btrfs"
	drafts[0].Bytes = "125829120"
	drafts[0].NoMount = false
	drafts[0].MountPoint = "/mnt/btrfs-files"
	p.reader.mu.Lock()
	p.reader.s.Capabilities = append(p.reader.s.Capabilities,
		inventory.Capability{Feature: "format:btrfs", State: "ready"},
		inventory.Capability{Feature: "mount:btrfs", State: "ready"})
	p.reader.mu.Unlock()
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-btrfs-mount", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	if !contains(p.calls, "mount") || !contains(p.calls, "fstab") {
		t.Fatal("Btrfs mount or persistent policy missing", p.calls)
	}
}

func TestEditorFormatsAvailableExchangeFilesystemsWithReviewedUUID(t *testing.T) {
	for _, filesystem := range []string{"exfat", "ntfs"} {
		t.Run(filesystem, func(t *testing.T) {
			p, s, tasks, drafts := blankTwoCreatesFixture(t)
			drafts = drafts[:1]
			drafts[0].Filesystem = filesystem
			p.reader.mu.Lock()
			p.reader.s.Capabilities = append(p.reader.s.Capabilities,
				inventory.Capability{Feature: "format:" + filesystem, State: "ready"},
				inventory.Capability{Feature: "editor-format:" + filesystem, State: "ready"})
			p.reader.mu.Unlock()
			preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(preview.Operations) != 1 || !dataFilesystemUUID(filesystem, preview.Operations[0].FSUUID) {
				t.Fatalf("planned UUID does not match %s: %#v", filesystem, preview.Operations)
			}
			task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-"+filesystem, preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			if result := done(t, tasks, task.ID); result.State != "succeeded" {
				t.Fatal(result, p.calls)
			}
			if p.configuredFilesystem != filesystem {
				t.Fatalf("wrong no-auto-mount policy: %q", p.configuredFilesystem)
			}
			tool := "mkfs.exfat"
			if filesystem == "ntfs" {
				tool = "format-ntfs"
			}
			if !slices.ContainsFunc(p.calls, func(call string) bool { return strings.HasPrefix(call, tool+" ") }) {
				t.Fatal("format command missing", p.calls)
			}
		})
	}
}

func TestEditorFormatsAndMountsAvailableNTFS(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	drafts = drafts[:1]
	drafts[0].Filesystem = "ntfs"
	drafts[0].NoMount = false
	drafts[0].MountPoint = "/mnt/windows-files"
	p.reader.mu.Lock()
	p.reader.s.Capabilities = append(p.reader.s.Capabilities,
		inventory.Capability{Feature: "format:ntfs", State: "ready"},
		inventory.Capability{Feature: "editor-format:ntfs", State: "ready"},
		inventory.Capability{Feature: "mount:ntfs", State: "ready"})
	p.reader.mu.Unlock()
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-ntfs-mount", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	if p.configuredFilesystem != "ntfs" || !contains(p.calls, "mount") || !contains(p.calls, "fstab") {
		t.Fatal("NTFS mount or UUID policy missing", p.calls)
	}
}

func TestEditorReformatsExistingExchangeFilesystemOnlyWithExplicitEraseCapability(t *testing.T) {
	for _, filesystem := range []string{"exfat", "ntfs"} {
		t.Run(filesystem, func(t *testing.T) {
			r, p, s, tasks := runFixture(t)
			oldUUID := "ABCD-1234"
			if filesystem == "ntfs" {
				oldUUID = "1234567890ABCDEF"
			}
			r.mu.Lock()
			r.s.Resources[1].Filesystem = filesystem
			r.s.Resources[1].Details["filesystemUUID"] = oldUUID
			r.s.Resources[2].Filesystem = filesystem
			r.s.Resources[2].Identity.UUID = oldUUID
			r.s.Capabilities = append(r.s.Capabilities, inventory.Capability{Feature: "editor-data-erase", State: "ready"})
			r.mu.Unlock()
			draft := EditorDraft{ID: "reformat", Kind: "format", ResourceID: "part", Purpose: "files", Filesystem: "ext4", NoMount: true}
			preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), []EditorDraft{draft}, true)
			if err != nil {
				t.Fatal(err)
			}
			if !contains(preview.Plan.Request.Capabilities, "editor-data-erase") {
				t.Fatal("reviewed plan omitted explicit data erase capability")
			}
			task, err := s.ApplyEditor(context.Background(), preview.Plan, "reformat-"+filesystem, preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			if result := done(t, tasks, task.ID); result.State != "succeeded" {
				t.Fatalf("reformat state=%s error=%s steps=%v calls=%v", result.State, result.Error, result.Steps, p.calls)
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }

func blankTwoCreatesFixture(t *testing.T) (*layoutProvider, *Service, *execution.Manager, []EditorDraft) {
	t.Helper()
	r, p, s, tasks := runFixture(t)
	r.mu.Lock()
	r.s.Resources = r.s.Resources[:1]
	r.mu.Unlock()
	for number := range p.parts {
		delete(p.parts, number)
	}
	p.freeRanges()
	return p, s, tasks, []EditorDraft{
		{ID: "first", Kind: "create", StartSector: "8192", Bytes: "33554432", AlignmentMiB: 4, NoMount: true},
		{ID: "second", Kind: "create", StartSector: "73728", Bytes: "16777216", AlignmentMiB: 4, NoMount: true},
	}
}

func TestEditorReviewsOldExt4SignatureBeforeTwoPartitionWrite(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	first := Bounds{8192, 73727}
	p.residuals = map[Bounds]EditorResidual{first: {Bounds: first, Filesystem: "ext4", UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	var reviewed *EditorResidual
	for _, op := range preview.Operations {
		if op.Bounds == first {
			reviewed = op.Residual
		}
	}
	if preview.Confirmation == "" || reviewed == nil || reviewed.UUID != p.residuals[first].UUID || len(p.calls) != 0 {
		t.Fatal("old signature was not reviewed before writes", preview.Confirmation, preview.Operations, p.calls)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-two-residual", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	protected, firstWrite := -1, -1
	for i, call := range p.calls {
		if call == "policy false" && protected < 0 {
			protected = i
		}
		if strings.HasPrefix(call, "parted ") && firstWrite < 0 {
			firstWrite = i
		}
	}
	if protected < 0 || firstWrite < 0 || protected >= firstWrite {
		t.Fatal("old residual UUID was not protected before the first table write", p.calls)
	}
}

func TestEditorReviewsAndClearsOldBtrfsSignatureBeforeFormatting(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	first := Bounds{8192, 73727}
	uuid := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	p.residuals = map[Bounds]EditorResidual{first: {Bounds: first, Filesystem: "btrfs", UUID: uuid}}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Confirmation == "" || preview.Operations[0].Residual == nil || preview.Operations[0].Residual.Filesystem != "btrfs" || len(p.calls) != 0 {
		t.Fatal("Btrfs residual was not reviewed before writes", preview, p.calls)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-btrfs-residual", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	clear, created, format := -1, -1, -1
	for i, call := range p.calls {
		if call == "clear-range 8192-73727" {
			clear = i
		}
		if strings.Contains(call, " mkpart ") && created < 0 {
			created = i
		}
		if strings.HasPrefix(call, "mkfs.ext4 ") {
			format = i
			break
		}
	}
	if clear < 0 || created < 0 || format < 0 || clear >= created || created >= format {
		t.Fatal("Btrfs signature was not cleared before partition creation", p.calls)
	}
}

func TestEditorStopsWhenNewPartitionCannotVerifyReviewedExt4(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	first := Bounds{8192, 73727}
	p.residuals = map[Bounds]EditorResidual{first: {Bounds: first, Filesystem: "ext4", UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	p.omitResidualFilesystem = true
	p.unexpectedAfterClear = &EditorResidual{Bounds: first, Filesystem: "ext4", UUID: p.residuals[first].UUID}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-unverified-ext4-residual", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "failed" || len(result.Steps) == 0 || !strings.Contains(result.Steps[0].Error, "EDITOR_UNEXPECTED_SIGNATURE") {
		t.Fatal("unverified old filesystem was accepted", result.Error, result.Steps, p.calls)
	}
	for _, call := range p.calls {
		if strings.HasPrefix(call, "mkfs.") || strings.HasPrefix(call, "clear-header ") || strings.HasPrefix(call, "clear-btrfs ") {
			t.Fatal("old filesystem was overwritten without identity proof", p.calls)
		}
	}
}

func TestEditorRejectsNewResidualBeforeFirstWrite(t *testing.T) {
	p, s, tasks, drafts := blankTwoCreatesFixture(t)
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	first := Bounds{8192, 73727}
	p.residuals = map[Bounds]EditorResidual{first: {Bounds: first, Filesystem: "ext4", UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-residual-changed", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	wrote := false
	for _, call := range p.calls {
		if strings.HasPrefix(call, "parted ") || strings.HasPrefix(call, "mkfs.ext4 ") || strings.HasPrefix(call, "clear-header ") {
			wrote = true
		}
	}
	if result.State != "failed" || wrote || !strings.Contains(result.Steps[0].Error, "EDITOR_RESIDUAL_CHANGED") {
		t.Fatal("changed residual was not rejected before writes", result, p.calls)
	}
}

func TestEditorRejectsChangedReviewedResidualBeforeFstabOrDiskWrite(t *testing.T) {
	for _, filesystem := range []string{"ext4", "btrfs"} {
		t.Run(filesystem, func(t *testing.T) {
			p, s, tasks, drafts := blankTwoCreatesFixture(t)
			first := Bounds{8192, 73727}
			p.residuals = map[Bounds]EditorResidual{first: {Bounds: first, Filesystem: filesystem, UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}}
			preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
			if err != nil {
				t.Fatal(err)
			}
			p.residuals[first] = EditorResidual{Bounds: first, Filesystem: filesystem, UUID: "ffffffff-bbbb-cccc-dddd-eeeeeeeeeeee"}
			task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-reviewed-residual-changed-"+filesystem, preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			result := done(t, tasks, task.ID)
			for _, call := range p.calls {
				if call == "policy false" || call == "fstab" || strings.HasPrefix(call, "parted ") || strings.HasPrefix(call, "mkfs.ext4 ") || strings.HasPrefix(call, "clear-header ") || strings.HasPrefix(call, "clear-btrfs ") {
					t.Fatalf("stale plan produced a side effect before residual rejection: %q; all calls: %#v", call, p.calls)
				}
			}
			if result.State != "failed" || !strings.Contains(result.Steps[0].Error, "EDITOR_RESIDUAL_CHANGED") {
				t.Fatal("changed reviewed residual was not rejected before every side effect", result, p.calls)
			}
		})
	}
}

func TestEditorRejectsDuplicateResidualUUIDsBeforeCreatingTwoPartitions(t *testing.T) {
	p, s, _, drafts := blankTwoCreatesFixture(t)
	first := Bounds{8192, 73727}
	second := Bounds{73728, 106495}
	p.residuals = map[Bounds]EditorResidual{
		first:  {Bounds: first, Filesystem: "ext4", UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"},
		second: {Bounds: second, Filesystem: "ext4", UUID: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"},
	}
	_, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err == nil || !strings.Contains(err.Error(), "EDITOR_RESIDUAL_UUID_DUPLICATE") || len(p.calls) != 0 {
		t.Fatal("duplicate residual UUIDs were not rejected before writes", err, p.calls)
	}
}

func TestEditorRejectsResidualUUIDCollisionWithPreservedFilesystem(t *testing.T) {
	r, p, s, _ := runFixture(t)
	bound := Bounds{204800, 237567}
	p.residuals = map[Bounds]EditorResidual{
		bound: {Bounds: bound, Filesystem: "ext4", UUID: strings.ToUpper(r.s.Resources[2].Identity.UUID)},
	}
	drafts := []EditorDraft{{ID: "new", Kind: "create", StartSector: "204800", Bytes: "16777216", AlignmentMiB: 4, NoMount: true}}
	_, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err == nil || !strings.Contains(err.Error(), "EDITOR_RESIDUAL_UUID_CONFLICT") || len(p.calls) != 0 {
		t.Fatal("residual UUID collision with a preserved filesystem was not rejected before writes", err, p.calls)
	}
}

func TestEditorFailureStopsLaterWritesAndReportsActualPartialState(t *testing.T) {
	for _, test := range []struct {
		name, fail string
		wrong      bool
		forbid     string
	}{
		{"delete", " rm ", false, "mkpart"}, {"format", "mkfs.ext4", false, "mount"}, {"node", "", true, "mkfs.ext4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, p, s, tasks := runFixture(t)
			preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), twoCreates(), true)
			if err != nil {
				t.Fatal(err)
			}
			p.fail = test.fail
			p.wrongNode = test.wrong
			task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-failure-"+test.name, preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			result := done(t, tasks, task.ID)
			if result.State != "failed" || len(result.ObservedResources) == 0 {
				t.Fatal(result)
			}
			for _, call := range p.calls {
				if strings.Contains(call, test.forbid) {
					t.Fatal("later write after failure", p.calls)
				}
			}
		})
	}
}

func TestEditorPreservesExactNeighborEntryUUIDAndIdentity(t *testing.T) {
	r, p, s, tasks := runFixture(t)
	neighbor := r.s.Resources[1]
	neighbor.ID = "neighbor"
	neighbor.Name = "testdisk2"
	neighbor.CurrentPath = "/dev/testdisk2"
	neighbor.Filesystem = ""
	neighbor.Identity = inventory.Identity{Key: "neighbor-key", UUID: "00000002-0000-0000-0000-000000000000", Reliable: true}
	neighbor.Revision = "neighbor-original"
	bytes := "20971520"
	neighbor.Capacity.BlockBytes = &bytes
	neighbor.Extent = ptrExtent(extent(Bounds{204800, 245759}, 512))
	neighbor.Details = map[string]string{"majorMinor": "7:2", "logicalSectorBytes": "512", "partitionNumber": "2", "holdersState": "fresh", "kernelRangeState": "fresh", "kernelStart512": "204800", "kernelLength512": "40960"}
	p.parts[2] = Bounds{204800, 245759}
	r.s.Resources = append(r.s.Resources, neighbor)
	p.freeRanges()
	before, _ := p.GPT(context.Background(), r.s.Resources[0])
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), twoCreates(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Preserved) != 1 || preview.Preserved[0].ID != neighbor.ID || preview.Operations[2].Number != 3 {
		t.Fatal(preview)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-neighbor-preserved", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "succeeded" {
		t.Fatal(result)
	}
	after, _ := p.GPT(context.Background(), r.s.Resources[0])
	if string(before.entry(2)) != string(after.entry(2)) {
		t.Fatal("neighbor GPT changed")
	}
	actual, _ := r.s.Resource(neighbor.ID)
	if editorFact(actual) != editorFact(neighbor) {
		t.Fatal("neighbor identity changed")
	}
}

func TestEditorLaterHandoffAcceptsOnlyItsPreviouslyVerifiedOwnerSubtree(t *testing.T) {
	r, p, s, _ := runFixture(t)
	r.s.Resources[1].Consumers = []inventory.Consumer{{ID: "holder:owned-pool", Purpose: "已由本方案交给系统池"}}
	w := editorRun{m: s, p: EditorParameters{Parent: r.s.Resources[0]}, table: GPT{Sector: 512}}
	if err := w.idle(context.Background(), r.s); err == nil {
		t.Fatal("unknown holder accepted")
	}
	w.preparedOwners = map[string]bool{"part": true}
	if err := w.idle(context.Background(), r.s); err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 0 {
		t.Fatal("idle check wrote")
	}
}
