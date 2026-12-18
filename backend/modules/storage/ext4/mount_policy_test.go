package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
)

func TestExplicitMountPolicyPreservesFilesAndLegacyDefault(t *testing.T) {
	for _, mode := range []string{"omitted", "enabled", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			r, p := mountedFixture()
			tasks := execution.New(r, t.TempDir())
			s := New(r, tasks, p)
			var automatic *bool
			if mode != "omitted" {
				value := mode == "enabled"
				automatic = &value
			}
			uuid := r.s.Resources[2].Identity.UUID
			preview, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/existing", AutoMount: automatic}}, true)
			if err != nil || len(p.calls) != 0 {
				t.Fatal(preview, err, p.calls)
			}
			parameters, err := decodeParameters(preview.Plan)
			if err != nil || parameters.Operations[0].FSUUID != uuid || mode == "disabled" && (parameters.Operations[0].AutoMount == nil || *parameters.Operations[0].AutoMount) {
				t.Fatal(parameters, err)
			}
			if mode == "omitted" && strings.Contains(string(preview.Plan.Request.Parameters), "autoMount") {
				t.Fatal("legacy signed payload gained an explicit policy")
			}
			task, err := s.Apply(context.Background(), preview.Plan, "mount-policy-"+mode, "", true, true)
			if err != nil {
				t.Fatal(err)
			}
			result := done(t, tasks, task.ID)
			calls := strings.Join(p.calls, "|")
			if result.State != "succeeded" || p.fileData != "retained sentinel" || r.s.Resources[2].Identity.UUID != uuid || !strings.Contains(calls, "mount") || strings.Contains(calls, "mkfs") || strings.Contains(calls, "parted") {
				t.Fatalf("state=%s error=%s calls=%s", result.State, result.Error, calls)
			}
			if mode == "disabled" && (!strings.Contains(calls, "policy false") || strings.Contains(calls, "fstab")) || mode != "disabled" && !strings.Contains(calls, "fstab") {
				t.Fatal("wrong boot policy writer", calls)
			}
			count := len(p.calls)
			retry, err := s.Apply(context.Background(), preview.Plan, "mount-policy-"+mode, "", true, true)
			if err != nil || retry.ID != task.ID || len(p.calls) != count {
				t.Fatal("retry repeated mount or policy write", retry, err)
			}
		})
	}
}

type legacyMountProvider struct{ Provider }

func TestExplicitDisabledPolicyRequiresTrustedCompleteWriter(t *testing.T) {
	r, p := mountedFixture()
	s := New(r, execution.New(r, t.TempDir()), legacyMountProvider{p})
	automatic := false
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/files", AutoMount: &automatic}}, true); err == nil || !strings.Contains(err.Error(), "MOUNT_POLICY_UNAVAILABLE") || len(p.calls) != 0 {
		t.Fatal("unsupported policy was accepted", err, p.calls)
	}
	if _, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/files"}}, true); err != nil {
		t.Fatal("legacy provider default changed", err)
	}
}

func TestDisabledPolicyPendingChangeStopsBeforeMount(t *testing.T) {
	r, p := mountedFixture()
	tasks := execution.New(r, t.TempDir())
	s := New(r, tasks, p)
	automatic := false
	preview, err := s.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/files", AutoMount: &automatic}}, true)
	if err != nil {
		t.Fatal(err)
	}
	p.configErr = errors.New("FSTAB_PENDING_UNKNOWN")
	task, err := s.Apply(context.Background(), preview.Plan, "mount-policy-pending-change", "", true, true)
	if err == nil {
		if result := done(t, tasks, task.ID); result.State != "failed" {
			t.Fatal(result)
		}
	}
	if len(p.calls) != 0 || p.fileData != "retained sentinel" {
		t.Fatal("pending config caused effects", p.calls)
	}
}

func TestEditorSignedDisabledPolicyIsSharedWithOrdinaryMount(t *testing.T) {
	_, p, s, tasks := runFixture(t)
	drafts := twoCreates()
	automatic := false
	drafts[1].AutoMount = &automatic
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil || preview.Operations[1].AutoMount == nil || *preview.Operations[1].AutoMount {
		t.Fatal(preview, err)
	}
	var payload map[string]any
	if err = json.Unmarshal(preview.Plan.Request.Parameters, &payload); err != nil || !strings.Contains(string(preview.Plan.Request.Parameters), `"autoMount":false`) {
		t.Fatal("policy absent from signature", err)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-mount-policy", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	calls := strings.Join(p.calls, "|")
	if result.State != "succeeded" || strings.Count(calls, "policy false") != 2 || strings.Count(calls, "fstab") != 1 {
		t.Fatalf("editor state=%s error=%s calls=%s", result.State, result.Error, calls)
	}
}

func TestMountPolicyCannotBeAttachedToNonMountingEditorOperations(t *testing.T) {
	for _, kind := range []string{"delete", "no-mount", "apps"} {
		t.Run(kind, func(t *testing.T) {
			_, p, s, _ := runFixture(t)
			drafts := twoCreates()
			automatic := false
			switch kind {
			case "delete":
				drafts[0].AutoMount = &automatic
			case "no-mount":
				drafts[1].NoMount = true
				drafts[1].MountPoint = ""
				drafts[1].AutoMount = &automatic
			case "apps":
				drafts[1].Purpose = "apps"
				drafts[1].AutoMount = &automatic
			}
			if _, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true); err == nil || !strings.Contains(err.Error(), "MOUNT_POLICY_SCOPE_INVALID") || len(p.calls) != 0 {
				t.Fatal("irrelevant policy ignored", err, p.calls)
			}
		})
	}
}
