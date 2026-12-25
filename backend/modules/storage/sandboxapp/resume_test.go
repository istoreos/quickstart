package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestResumeUsesOriginalFormatEvidenceAndExistingFilesystem(t *testing.T) {
	for _, mode := range []string{"before-format", "unknown-format-no-fs", "complete-fs", "different-fs"} {
		t.Run(mode, func(t *testing.T) {
			n, s, _ := startFixture(t)
			f := &activationFixture{service: n, failure: errors.New("fault before completion"), formatAttempt: mode != "before-format"}
			n.Preparation = f
			f.service = n
			preview, err := n.Preflight(context.Background(), Draft{Kind: "enable", ResourceID: "lv:volume1"}, true)
			if err != nil {
				t.Fatal(err)
			}
			old, err := n.Apply(context.Background(), preview.Plan, "root-resume-original", Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			old = waitStartTask(t, n, old.ID)
			if old.State != "failed" {
				t.Fatal(old.State)
			}
			root, before, err := n.Roots.Load()
			if err != nil {
				t.Fatal(err)
			}
			lv := &s.Resources[3]
			lv.Details["rootSandboxClaim"] = root.Volume.ID
			lv.Details["rootSandboxTask"] = old.ID
			lv.Details["rootSandboxPhase"] = "initializing"
			lv.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
			if mode == "complete-fs" || mode == "different-fs" {
				lv.Filesystem = "ext4"
				uuid := root.Volume.FSUUID
				if mode == "different-fs" {
					uuid = "99999999-9999-4999-8999-999999999999"
				}
				s.Resources = append(s.Resources, inventory.Resource{ID: "fs:root", Kind: "filesystem", ReadState: inventory.Fresh, Filesystem: "ext4", Identity: inventory.Identity{Key: "fs:root", UUID: uuid, Reliable: true}, Parents: []string{lv.ID}, Details: map[string]string{"rootSandboxClaim": root.Volume.ID, "rootSandboxTask": old.ID, "rootSandboxPhase": "initializing", "ext4GeometryState": "fresh"}, Consumers: []inventory.Consumer{{ID: root.ConsumerID()}}})
			}
			n.Reader = reader{s}
			n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			f.service = n
			view, err := n.Preflight(context.Background(), Draft{Kind: "resume", ResourceID: "lv:volume1"}, true)
			if mode == "unknown-format-no-fs" || mode == "different-fs" {
				if err == nil {
					t.Fatal("unsafe resume accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var params Parameters
			if err = json.Unmarshal(view.Plan.Request.Parameters, &params); err != nil {
				t.Fatal(err)
			}
			if params.PreviousTaskID != old.ID || params.AllowFormat != (mode == "before-format") || view.Plan.Request.RootSandboxClaim == nil {
				t.Fatal(params)
			}
			_, after, err := n.Roots.Load()
			if err != nil || string(before) != string(after) {
				t.Fatal("resume preflight wrote", err)
			}
			f.failure = nil
			f.formatAttempt = false
			next, err := n.Apply(context.Background(), view.Plan, "root-resume-next", Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			next = waitStartTask(t, n, next.ID)
			if next.State != execution.AwaitingReboot {
				t.Fatal(next.State, next.Steps)
			}
			current, _, err := n.Roots.Load()
			if err != nil || current.TaskID != next.ID || current.Volume.UUID != root.Volume.UUID || current.Volume.FSUUID != root.Volume.FSUUID {
				t.Fatal(current, err)
			}
		})
	}
}
