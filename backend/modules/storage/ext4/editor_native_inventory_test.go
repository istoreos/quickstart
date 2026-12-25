package ext4

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type nativeInventoryProvider struct {
	*batchEditorProvider
	table GPT
}

func (p *nativeInventoryProvider) GPT(context.Context, inventory.Resource) (GPT, error) {
	return p.table, nil
}

func TestEditorReal128InventoryFitsBudgetWithoutLosingExecutionFacts(t *testing.T) {
	var fixture struct {
		Snapshot inventory.Snapshot `json:"snapshot"`
		Table    GPT                `json:"table"`
		Entries  []byte             `json:"entries"`
		DiskID   string             `json:"diskId"`
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "product", "storage-production-20261130", "M5", "partition-planning", "native-128-inventory-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	_, provider, _, _, _ := batchEditorFixture(t, fixture.Table.Sector)
	fixture.Table.Entries = fixture.Entries
	fixture.Snapshot.UsageFacts = nil
	for i := range fixture.Snapshot.Resources {
		r := &fixture.Snapshot.Resources[i]
		if r.Kind == "partition" {
			r.Details["partitionName"] = strings.Repeat("盘", 36)
		}
		if r.Kind == "filesystem" {
			fixture.Snapshot.UsageFacts = append(fixture.Snapshot.UsageFacts, inventory.UUIDMountUsage(r.Identity.UUID, "/mnt/"+filepath.Base(r.CurrentPath)))
		}
	}
	fixture.Snapshot.UsageRevision = inventory.UsageRevision(fixture.Snapshot.UsageFacts)
	r := &fakeReader{s: fixture.Snapshot}
	provider.reader = r
	p := &nativeInventoryProvider{batchEditorProvider: provider, table: fixture.Table}
	tasks := execution.New(r, t.TempDir())
	s := New(r, tasks, p)
	s.SetMountNamer(func(_ context.Context, path string) (string, error) { return "/mnt/" + filepath.Base(path), nil })
	before, _ := json.Marshal(r.s)
	status, err := s.InspectEditor(context.Background(), EditorScope{DiskID: fixture.DiskID}, true)
	if err != nil || status.Ready == nil {
		t.Fatal("native preparation", err)
	}
	drafts := []EditorDraft{}
	for _, resource := range r.s.Resources {
		projected := editorResource(resource)
		if editorFact(projected) != editorFact(resource) || projected.Extent != resource.Extent || projected.Capacity.BlockBytes != resource.Capacity.BlockBytes || projected.Name != resource.Name {
			t.Fatal("projection changed execution fact or review geometry", resource.ID)
		}
		if resource.Kind == "partition" {
			n := resource.Details["partitionNumber"]
			drafts = append(drafts, EditorDraft{ID: "delete-" + n, Kind: "delete", ResourceID: resource.ID})
		}
	}
	for _, resource := range r.s.Resources {
		if resource.Kind != "partition" {
			continue
		}
		n := resource.Details["partitionNumber"]
		drafts = append(drafts, EditorDraft{ID: "create-" + n, Kind: "create", StartSector: resource.Extent.StartSector, Bytes: *resource.Capacity.BlockBytes, AlignmentMiB: 4, NoMount: true, PartitionName: strings.Repeat("新", 36)})
	}
	preview, err := s.PreflightEditor(context.Background(), *status.Ready, drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Operations) != 256 {
		t.Fatal("native fixture did not exercise all replacements")
	}
	assertBatchRequestFits(t, preview)
	after, _ := json.Marshal(r.s)
	if string(after) != string(before) || len(p.calls) != 0 {
		t.Fatal("projection changed source inventory or wrote during review")
	}
	for _, op := range preview.Operations {
		if op.Original != nil {
			original, ok := r.s.Resource(op.Original.ID)
			if !ok || editorFact(*op.Original) != editorFact(original) {
				t.Fatal(fmt.Sprint("operation lost an original execution binding: ", op.ID))
			}
		}
	}
}
