package purpose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type editorHostReceiver struct{}

func (editorHostReceiver) Ready(context.Context) error { return nil }
func (editorHostReceiver) LayoutStep(context.Context, inventory.Snapshot, string, string, string) (execution.Step, error) {
	panic("planning must not hand off a node")
}
func TestEditorHostPlansLogicalBudgetWithoutInventingANode(t *testing.T) {
	m, f := setup(t, 512)
	for _, cap := range []string{"lvm", "thin", "thin-check", "thin-size"} {
		f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: cap, State: "ready"})
	}
	m.SetHostReceiver(editorHostReceiver{})
	spec, err := m.PlanEditorUse(context.Background(), f.s, "host", 512*alignment)
	if err != nil {
		t.Fatal(err)
	}
	var part Part
	if json.Unmarshal(spec.Payload, &part) != nil || part.Bytes != 512*alignment || !strings.HasPrefix(part.Pool.VGName, "qs_host_") || part.Number != 0 {
		t.Fatal(spec)
	}
	if f.writes != 0 {
		t.Fatal("owner preflight wrote")
	}
	f.s.Capabilities = append(f.s.Capabilities, inventory.Capability{Feature: "lighthost", State: "missing", ReasonCode: "OWNER_NOT_INSTALLED"})
	if _, err = m.PlanEditorUse(context.Background(), f.s, "host", 512*alignment); err == nil || !strings.Contains(err.Error(), "OWNER_NOT_INSTALLED") {
		t.Fatal(err)
	}
	if _, err = m.PlanEditorUse(context.Background(), f.s, "apps", 512*alignment); err == nil {
		t.Fatal("missing system owner accepted")
	}
}
