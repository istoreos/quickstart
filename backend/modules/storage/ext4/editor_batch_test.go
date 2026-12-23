package ext4

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

// Preserve the native provider's command journaling contract, including its
// nested observer. A provider that merely counts calls hides journal limits.
type batchEditorProvider struct{ *layoutProvider }

func (p *batchEditorProvider) BeginEditor(ctx context.Context, _ string, names []string) (context.Context, func() error, error) {
	// Enforce the native hotplug boundary rather than accepting arbitrary lists.
	if len(names) == 0 || len(names) > 256 {
		return ctx, nil, fmt.Errorf("native hotplug scope budget: %d", len(names))
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			return ctx, nil, fmt.Errorf("duplicate kernel name: %s", n)
		}
		seen[n] = true
	}
	return ctx, func() error { return nil }, nil
}

func (p *batchEditorProvider) GPT(_ context.Context, disk inventory.Resource) (GPT, error) {
	bytes, sector, err := geometry(disk)
	if err != nil {
		return GPT{}, err
	}
	return readGPT(gptImage(sector, bytes, p.parts), sector, bytes)
}
func (p *batchEditorProvider) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	return lease.Run(ctx, phase, func() error { return p.layoutProvider.RunBlock(ctx, phase, tool, intent, args...) })
}
func (p *batchEditorProvider) EnsureNoAutoMount(ctx context.Context, uuid, target string) (bool, error) {
	var created bool
	err := lease.Run(ctx, "原子保存UUID开机挂载", func() error { var e error; created, e = p.fakeProvider.EnsureNoAutoMount(ctx, uuid, target); return e })
	return created, err
}
func (p *batchEditorProvider) ConfigureMount(ctx context.Context, uuid, target string, enabled bool) error {
	return lease.Run(ctx, "原子保存UUID开机挂载", func() error { return p.fakeProvider.ConfigureMount(ctx, uuid, target, enabled) })
}
func batchEditorFixture(t *testing.T, sector uint64) (*fakeReader, *batchEditorProvider, *Service, *execution.Manager, string) {
	t.Helper()
	r, fp := fixture()
	bytes := "4294967296"
	fp.sector = sector
	r.s.Resources[0].Capacity.BlockBytes = &bytes
	r.s.Resources[0].Details["logicalSectorBytes"] = fmt.Sprint(sector)
	r.s.Resources[0].PartitionTable = "gpt"
	r.s.UsageRevision = usageHash()
	p := &batchEditorProvider{&layoutProvider{editorProvider: &editorProvider{fakeProvider: fp}}}
	p.freeRanges()
	dir := t.TempDir()
	tasks := execution.New(r, dir)
	s := New(r, tasks, p)
	s.SetMountNamer(func(_ context.Context, path string) (string, error) { return "/mnt/" + filepath.Base(path), nil })
	return r, p, s, tasks, dir
}
func batchCreates(sector uint64, count int) []EditorDraft {
	drafts := make([]EditorDraft, count)
	for i := range drafts {
		drafts[i] = EditorDraft{ID: fmt.Sprint("new-", i), Kind: "create", StartSector: fmt.Sprint((4*1024*1024 + uint64(i)*16*1024*1024) / sector), Bytes: "16777216", AlignmentMiB: 4, NoMount: true}
	}
	return drafts
}
func assertBatchRequestFits(t *testing.T, preview EditorPreview) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"plan": preview.Plan, "idempotencyKey": strings.Repeat("k", 128), "confirmation": preview.Confirmation, "acknowledged": true})
	if err != nil || len(raw) >= 512*1024 {
		t.Fatalf("reviewed batch does not fit the existing HTTP bound: bytes=%d error=%v", len(raw), err)
	}
	t.Logf("reviewed apply payload: %d bytes", len(raw))
}
func TestEditorBatch128SlotsAnd256ReplacementBudget(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		t.Run(fmt.Sprint(sector), func(t *testing.T) {
			r, p, s, _, _ := batchEditorFixture(t, sector)
			preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), batchCreates(sector, 128), true)
			if err != nil {
				t.Fatal("128-partition plan rejected", err)
			}
			if len(preview.Operations) != 128 || preview.Operations[127].Number != 128 {
				t.Fatal("partition slots were truncated")
			}
			assertBatchRequestFits(t, preview)
			if _, err = s.PreflightEditor(context.Background(), editorPlan(t, s), batchCreates(sector, 129), true); err == nil || !strings.Contains(err.Error(), "GPT_TABLE_FULL") {
				t.Fatal("129th slot not rejected before writes", err)
			}
			if len(p.calls) != 0 {
				t.Fatal("preflight wrote")
			}
			// Build an old, unmounted 128-partition inventory through the fake
			// provider; these setup calls never touch a real block device.
			for i, draft := range batchCreates(sector, 128) {
				start, _ := integer(draft.StartSector)
				if err = p.layoutProvider.RunBlock(context.Background(), "fixture", "parted", BlockIntent{}, "mkpart", fmt.Sprint(start)+"s", fmt.Sprint(start+16*1024*1024/sector-1)+"s"); err != nil {
					t.Fatal(err)
				}
				if err = p.layoutProvider.RunBlock(context.Background(), "fixture", "mkfs.ext4", BlockIntent{}, "-U", fmt.Sprintf("%08x-0000-0000-0000-000000000001", i+1), fmt.Sprint("/dev/testdisk", i+1)); err != nil {
					t.Fatal(err)
				}
			}
			p.calls = nil
			drafts := []EditorDraft{}
			for _, resource := range r.s.Resources {
				if resource.Kind == "partition" {
					drafts = append(drafts, EditorDraft{ID: "delete-" + resource.ID, Kind: "delete", ResourceID: resource.ID})
				}
			}
			drafts = append(drafts, batchCreates(sector, 128)...)
			preview, err = s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
			if err != nil || len(preview.Operations) != 256 {
				t.Fatalf("128 reviewed deletions + 128 creations rejected: count=%d error=%v", len(preview.Operations), err)
			}
			assertBatchRequestFits(t, preview)
			drafts = append(drafts, EditorDraft{ID: "over-budget", Kind: "create"})
			if _, err = s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true); err == nil || !strings.Contains(err.Error(), "EDITOR_PLAN_SIZE") {
				t.Fatal("operation budget not enforced", err)
			}
			if len(p.calls) != 0 {
				t.Fatal("replacement review wrote")
			}
		})
	}
}
func TestEditorBatch128CompletesWithinNativeJournalBound(t *testing.T) {
	r, p, s, tasks, dir := batchEditorFixture(t, 512)
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), batchCreates(512, 128), true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "full-128-native-journal", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		task, err = tasks.Get(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "queued" && task.State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("batch did not terminate")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if task.State != "succeeded" {
		t.Fatalf("batch stopped after %d provider effects: state=%s error=%s", len(p.calls), task.State, task.Error)
	}
	filesystems := 0
	for _, resource := range r.Snapshot(context.Background(), false).Resources {
		if resource.Kind == "filesystem" && resource.Filesystem == "ext4" && len(resource.Mounts) == 0 {
			filesystems++
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, task.ID+".json"))
	if err != nil || filesystems != 128 || len(p.calls) != 512 || len(raw) >= 512*1024 || len(task.Steps) >= 512 {
		t.Fatalf("incomplete physical-call or journal proof: filesystems=%d calls=%d bytes=%d steps=%d error=%v", filesystems, len(p.calls), len(raw), len(task.Steps), err)
	}
	t.Logf("128 filesystem results, %d native effects, %d journal entries, %d durable bytes", len(p.calls), len(task.Steps), len(raw))
	firstRaw := append([]byte(nil), raw...)
	drafts := []EditorDraft{}
	for _, resource := range r.Snapshot(context.Background(), false).Resources {
		if resource.Kind == "partition" {
			drafts = append(drafts, EditorDraft{ID: "delete-" + resource.ID, Kind: "delete", ResourceID: resource.ID})
		}
	}
	drafts = append(drafts, batchCreates(512, 128)...)
	preview, err = s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal("replacement review", err)
	}
	assertBatchRequestFits(t, preview)
	replacement, err := s.ApplyEditor(context.Background(), preview.Plan, "full-256-native-journal", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal("replacement acceptance", err)
	}
	deadline = time.Now().Add(90 * time.Second)
	for {
		replacement, err = tasks.Get(replacement.ID)
		if err != nil {
			t.Fatal(err)
		}
		if replacement.State != "queued" && replacement.State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("replacement did not terminate")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if replacement.State != "succeeded" {
		t.Fatalf("replacement state=%s error=%s", replacement.State, replacement.Error)
	}
	raw, err = os.ReadFile(filepath.Join(dir, replacement.ID+".json"))
	if err != nil || len(raw) >= 512*1024 || len(replacement.Steps) >= 512 {
		t.Fatalf("replacement journal bytes=%d entries=%d error=%v", len(raw), len(replacement.Steps), err)
	}
	old, err := os.ReadFile(filepath.Join(dir, task.ID+".json"))
	if err != nil || string(old) != string(firstRaw) {
		t.Fatal("original completed task history was changed")
	}
	t.Logf("256-operation replacement, %d journal entries, %d durable bytes; original history retained", len(replacement.Steps), len(raw))
}
