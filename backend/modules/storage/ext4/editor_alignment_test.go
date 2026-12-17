package ext4

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
)

func TestEditorRequiresFourMiBAtPlanAndApply(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		t.Run(fmt.Sprint(sector), func(t *testing.T) {
			r, p := fixture()
			p.sector = sector
			r.s.Resources[0].PartitionTable = "gpt"
			r.s.Resources[0].Details["logicalSectorBytes"] = fmt.Sprint(sector)
			r.s.UsageRevision = usageHash()
			tasks := execution.New(r, t.TempDir())
			s := New(r, tasks, &editorProvider{fakeProvider: p})
			s.SetMountNamer(func(_ context.Context, path string) (string, error) { return "/mnt/" + filepath.Base(path), nil })
			ready := editorPlan(t, s)
			valid := EditorDraft{ID: "aligned", Kind: "create", StartSector: fmt.Sprint(4 * 1024 * 1024 / sector), Bytes: "16777216", NoMount: true}
			for _, grain := range []uint64{0, 4} {
				draft := valid
				draft.AlignmentMiB = grain
				preview, err := s.PreflightEditor(context.Background(), ready, []EditorDraft{draft}, true)
				if err != nil {
					t.Fatal(err)
				}
				if preview.Operations[0].AlignmentMiB != 4 {
					t.Fatalf("requested %d MiB, signed %d MiB", grain, preview.Operations[0].AlignmentMiB)
				}
			}
			for _, mode := range []string{"one", "two", "start", "capacity"} {
				draft := valid
				switch mode {
				case "one":
					draft.AlignmentMiB = 1
				case "two":
					draft.AlignmentMiB = 2
				case "start":
					draft.StartSector = fmt.Sprint(1024 * 1024 / sector)
				case "capacity":
					draft.Bytes = "17825792" // 17 MiB: valid at the superseded 1 MiB grain.
				}
				if _, err := s.PreflightEditor(context.Background(), ready, []EditorDraft{draft}, true); err == nil || !strings.Contains(err.Error(), "EDITOR_ALIGNMENT_") && !strings.Contains(err.Error(), "EDITOR_ALLOCATION_") {
					t.Fatalf("%s accepted or failed for an unrelated reason: %v", mode, err)
				}
			}
			preview, err := s.PreflightEditor(context.Background(), ready, []EditorDraft{valid}, true)
			if err != nil {
				t.Fatal(err)
			}
			// A still-signed plan accepted before an upgrade must not bypass the
			// new rule merely because its signature and source remain valid.
			var params EditorParameters
			if err = json.Unmarshal(preview.Plan.Request.Parameters, &params); err != nil {
				t.Fatal(err)
			}
			params.Operations[0].AlignmentMiB = 1
			req := preview.Plan.Request
			req.Parameters, err = json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			old, err := tasks.Preflight(context.Background(), req, true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.ApplyEditor(context.Background(), old, "obsolete-editor-alignment", preview.Confirmation, true, true, ""); err == nil || !strings.Contains(err.Error(), "EDITOR_ALIGNMENT_") {
				t.Fatal("obsolete signed alignment accepted", err)
			}
			if len(p.calls) != 0 {
				t.Fatal("review or rejected apply caused writes", p.calls)
			}
		})
	}
}
