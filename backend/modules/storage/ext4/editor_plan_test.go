package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func usageHash() string { return inventory.UsageRevision(nil) }
func editorPlan(t *testing.T, s *Service) execution.Plan {
	t.Helper()
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: "disk"}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	return *status.Ready
}
func twoCreates() []EditorDraft {
	return []EditorDraft{
		{ID: "old", Kind: "delete", ResourceID: "part"},
		{ID: "first", Kind: "create", StartSector: "8192", Bytes: "33554432", MountPoint: "/mnt/first"},
		{ID: "second", Kind: "create", StartSector: "73728", Bytes: "16777216", MountPoint: "/mnt/second"},
	}
}
func TestEditorPlanCompilesSameDiskWithoutWritesOrFakeResources(t *testing.T) {
	r, p, s, _ := editorFixture(t, false)
	r.s.UsageRevision = usageHash()
	before, _ := json.Marshal(r.s)
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), twoCreates(), true)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Operations[1].Number != 1 || preview.Operations[2].Number != 2 || preview.Operations[1].Bytes != "33554432" || strings.Join(preview.Operations[2].DependsOn, ",") != "old" {
		t.Fatal(preview.Operations)
	}
	for _, op := range preview.Operations[1:] {
		if op.Original != nil {
			t.Fatal("future range disguised as real inventory")
		}
	}
	after, _ := json.Marshal(r.s)
	if string(before) != string(after) || len(p.calls) != 0 {
		t.Fatal("preflight wrote", p.calls)
	}
}

func TestEditorHostReservationPlansOnlyBlankGPTSpace(t *testing.T) {
	r, p, service, _ := hostReserveFixture(t)
	r.s.UsageRevision = usageHash()
	draft := EditorDraft{ID: "reserve", Kind: "create", Purpose: "host-reserve", StartSector: "204800", Bytes: "268435456", AlignmentMiB: 4}
	preview, err := service.PreflightEditor(context.Background(), editorPlan(t, service), []EditorDraft{draft}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Operations) != 1 || preview.Operations[0].Purpose != "host-reserve" || preview.Operations[0].Owner != nil || preview.Operations[0].FSUUID != "" || preview.Operations[0].Filesystem != "" || preview.Operations[0].PartitionName != "LightHost reserved" || len(p.calls) != 0 {
		t.Fatal("reservation must only describe a blank partition", preview.Operations, p.calls)
	}
	for name, change := range map[string]func(*EditorDraft){
		"filesystem": func(d *EditorDraft) { d.Filesystem = "ext4" },
		"mount":      func(d *EditorDraft) { d.MountPoint = "/mnt/host" },
		"name":       func(d *EditorDraft) { d.PartitionName = "other" },
		"no-mount":   func(d *EditorDraft) { d.NoMount = true },
		"too-small":  func(d *EditorDraft) { d.Bytes = "16777216" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := draft
			change(&invalid)
			if _, err := service.PreflightEditor(context.Background(), editorPlan(t, service), []EditorDraft{invalid}, true); err == nil {
				t.Fatal("invalid reservation accepted")
			}
		})
	}
	replaced := []EditorDraft{{ID: "old", Kind: "delete", ResourceID: "part"}, draft}
	replaced[1].StartSector = "8192"
	if _, err := service.PreflightEditor(context.Background(), editorPlan(t, service), replaced, true); err == nil || !strings.Contains(err.Error(), "EDITOR_HOST_RESERVE_NOT_EMPTY") {
		t.Fatal("reservation replaced existing partition", err)
	}
}

func TestSelectedPartitionPlanCannotTouchSiblingAndMaySplitOnlyItsOriginalExtent(t *testing.T) {
	r, p, service, _ := editorFixture(t, false)
	siblingBytes := "20972032"
	sibling := inventory.Resource{
		ID: "sibling", Name: "sdb2", Kind: "partition", CurrentPath: "/dev/sdb2", Parents: []string{"disk"},
		Owner: "unknown", ReadState: inventory.Fresh, Revision: "part-empty", Capacity: inventory.Capacity{BlockBytes: &siblingBytes},
		Extent: ptrExtent(extent(Bounds{210000, 250960}, 512)), Identity: inventory.Identity{Key: "part:sibling", UUID: "00000002-0000-0000-0000-000000000000", Reliable: true},
		Details: map[string]string{"partitionNumber": "2", "holdersState": "fresh", "majorMinor": "7:2", "kernelRangeState": "fresh", "kernelStart512": "210000", "kernelLength512": "40961"},
	}
	r.s.Resources = append(r.s.Resources, sibling)
	p.parts[2] = Bounds{210000, 250960}
	r.s.UsageRevision = usageHash()

	status, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RangeID: "part"}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	preview, err := service.PreflightEditor(context.Background(), *status.Ready, twoCreates(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Operations) != 3 || preview.Operations[0].Original == nil || preview.Operations[0].Original.ID != "part" {
		t.Fatal("selected partition was not the only released resource", preview.Operations)
	}
	for _, operation := range preview.Operations {
		if operation.Original != nil && operation.Original.ID == sibling.ID || operation.Bounds.Start < 2048 || operation.Bounds.End > 200000 {
			t.Fatal("operation escaped the selected partition", operation)
		}
	}
	foundSibling := false
	for _, preserved := range preview.Preserved {
		foundSibling = foundSibling || preserved.ID == sibling.ID
	}
	if !foundSibling || len(p.calls) != 0 {
		t.Fatal("sibling partition was not preserved without writes", preview.Preserved, p.calls)
	}

	outside := twoCreates()
	outside[1].StartSector = "204800"
	outside[1].Bytes = "16777216"
	if _, err = service.PreflightEditor(context.Background(), *status.Ready, outside, true); err == nil || !strings.Contains(err.Error(), "EDITOR_OUTSIDE_SCOPE") {
		t.Fatal("creation outside selected partition was accepted", err)
	}
}
func TestEditorPlanRefusesInvalidRangesAndStalePreparation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func([]EditorDraft) []EditorDraft
	}{
		{"no-delete", func(d []EditorDraft) []EditorDraft { return d[1:] }},
		{"overlap", func(d []EditorDraft) []EditorDraft { d[2].StartSector = "4096"; return d }},
		{"outside", func(d []EditorDraft) []EditorDraft { d[1].Bytes = "134217728"; return d }},
		{"unaligned", func(d []EditorDraft) []EditorDraft { d[1].StartSector = "2049"; return d }},
		{"tiny", func(d []EditorDraft) []EditorDraft { d[1].Bytes = "1048576"; return d }},
		{"overflow", func(d []EditorDraft) []EditorDraft { d[1].StartSector = "18446744073709549568"; return d }},
		{"duplicate", func(d []EditorDraft) []EditorDraft { d[1].ID = d[0].ID; return d }},
		{"mount-overlap", func(d []EditorDraft) []EditorDraft { d[2].MountPoint = "/mnt/first/sub"; return d }},
		{"invented-resource", func(d []EditorDraft) []EditorDraft { d[1].ResourceID = "future:first"; return d }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, p, s, _ := editorFixture(t, false)
			r.s.UsageRevision = usageHash()
			_, err := s.PreflightEditor(context.Background(), editorPlan(t, s), test.change(twoCreates()), true)
			if err == nil {
				t.Fatal("invalid plan accepted")
			}
			if len(p.calls) != 0 {
				t.Fatal(p.calls)
			}
		})
	}
	r, _, s, tasks := editorFixture(t, false)
	r.s.UsageRevision = usageHash()
	ready := editorPlan(t, s)
	expired, err := tasks.LimitExpiry(ready, time.Now().Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreflightEditor(context.Background(), expired, twoCreates(), true); err == nil || !strings.Contains(err.Error(), "EXPIRED") {
		t.Fatal(err)
	}
	r.s.Resources[1].Mounts = []string{"/mnt/remount"}
	if _, err = s.PreflightEditor(context.Background(), ready, twoCreates(), true); err == nil {
		t.Fatal("stale ready accepted")
	}
}
func TestEditorPlanUsesBackendMountNameAndMissingCapabilityBlocks(t *testing.T) {
	r, _, s, _ := editorFixture(t, false)
	r.s.UsageRevision = usageHash()
	s.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/from-backend", nil })
	d := []EditorDraft{{ID: "format", Kind: "format", ResourceID: "part"}}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), d, true)
	if err != nil || preview.Operations[0].MountPoint != "/mnt/from-backend" {
		t.Fatal(preview, err)
	}
	r.s.Capabilities[0].State = "missing"
	if _, err = s.PreflightEditor(context.Background(), editorPlan(t, s), d, true); err == nil {
		t.Fatal(errors.New("missing partition capability accepted"))
	}
}

type blankEditorProvider struct{ *editorProvider }

func (p blankEditorProvider) EmptyTable(ctx context.Context, r inventory.Resource) (GPT, error) {
	g, err := p.GPT(ctx, r)
	g.Digest = "empty:" + g.Digest
	return g, err
}
func TestEditorNewEmptyDiskHasExplicitGPTInitializationAndPartialCapacity(t *testing.T) {
	r, p := fixture()
	r.s.UsageRevision = usageHash()
	ep := blankEditorProvider{&editorProvider{fakeProvider: p}}
	s := New(r, execution.New(r, t.TempDir()), ep)
	ready := editorPlan(t, s)
	preview, err := s.PreflightEditor(context.Background(), ready, []EditorDraft{{ID: "new", Kind: "create", StartSector: "8192", Bytes: "33554432", MountPoint: "/mnt/partial"}}, true)
	if err != nil || !preview.InitializeGPT || preview.Operations[0].Bytes != "33554432" || len(p.calls) != 0 {
		t.Fatal(preview, err, p.calls)
	}
}
