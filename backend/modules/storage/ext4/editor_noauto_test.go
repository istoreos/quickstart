package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type policyFaultProvider struct {
	*layoutProvider
	pending, save, readback bool
}

func (p *policyFaultProvider) EnsureNoAutoMount(ctx context.Context, uuid, target string) (bool, error) {
	if p.save {
		return false, p.ConfigureMount(ctx, uuid, target, false)
	}
	created, err := p.fakeProvider.EnsureNoAutoMount(ctx, uuid, target)
	if err == nil && p.readback {
		return false, errors.New("injected policy readback failure")
	}
	return created, err
}
func (p *policyFaultProvider) CheckNoPendingFstab(context.Context) error {
	if p.pending {
		return errors.New("injected pending fstab")
	}
	return nil
}
func (p *policyFaultProvider) ConfigureMount(ctx context.Context, uuid, path string, enabled bool) error {
	if p.save {
		p.calls = append(p.calls, "failed disabled policy")
		return errors.New("injected save failure")
	}
	return p.fakeProvider.ConfigureMount(ctx, uuid, path, enabled)
}
func (p *policyFaultProvider) CheckFstabMode(context.Context, string, string, bool) error {
	if p.readback {
		return errors.New("injected policy readback failure")
	}
	return nil
}
func TestEditorNoAutoPolicyFailureStopsBeforeFormatting(t *testing.T) {
	for _, mode := range []string{"save", "readback", "success"} {
		t.Run(mode, func(t *testing.T) {
			r, lp, _, tasks := runFixture(t)
			p := &policyFaultProvider{layoutProvider: lp}
			s := New(r, tasks, p)
			s.SetMountNamer(func(_ context.Context, path string) (string, error) { return "/mnt/" + filepath.Base(path), nil })
			drafts := twoCreates()
			for i := range drafts {
				if drafts[i].Kind == "create" {
					drafts[i].NoMount = true
					drafts[i].MountPoint = ""
				}
			}
			preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
			if err != nil {
				t.Fatal(err)
			}
			p.save, p.readback = mode == "save", mode == "readback"
			task, err := s.ApplyEditor(context.Background(), preview.Plan, "policy-failure-"+mode, preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			result := done(t, tasks, task.ID)
			formats, policies, lastPolicy := 0, 0, -1
			for i, call := range p.calls {
				if call == "policy false" {
					policies++
					lastPolicy = i
				}
				if strings.HasPrefix(call, "mkfs.ext4 ") {
					formats++
					if lastPolicy < 0 {
						t.Fatal("mkfs preceded policy", p.calls)
					}
					lastPolicy = -1
				}
				if call == "mount" {
					t.Fatal("NoMount mounted", p.calls)
				}
			}
			if mode == "success" {
				if result.State != "succeeded" || formats != 2 || policies != 3 {
					t.Fatal(result, p.calls)
				}
			} else {
				if result.State != "failed" || formats != 0 {
					t.Fatal("later write after policy failure", result, p.calls)
				}
				if mode == "readback" && (policies != 1 || len(r.s.UsageFacts) != 1) {
					t.Fatal("partial disabled policy was discarded", p.calls, r.s.UsageFacts)
				}
			}
		})
	}
}
func TestEditorNoAutoRequiresReadablePolicyAndRejectsOldSignedPlan(t *testing.T) {
	r, lp, _, tasks := runFixture(t)
	p := &policyFaultProvider{layoutProvider: lp}
	s := New(r, tasks, p)
	ready := editorPlan(t, s)
	drafts := twoCreates()
	for i := range drafts {
		if drafts[i].Kind == "create" {
			drafts[i].NoMount = true
			drafts[i].MountPoint = ""
		}
	}
	if _, err := s.PreflightEditor(context.Background(), ready, drafts, true); err == nil || !strings.Contains(err.Error(), "EDITOR_NOAUTO_UNAVAILABLE") {
		t.Fatal(err)
	}
	s.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/test", nil })
	p.pending = true
	if _, err := s.PreflightEditor(context.Background(), ready, drafts, true); err == nil || !strings.Contains(err.Error(), "injected pending") {
		t.Fatal(err)
	}
	p.pending = false
	preview, err := s.PreflightEditor(context.Background(), ready, drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	req := preview.Plan.Request
	req.Capabilities = []string{"partition", "ext4"}
	old, err := tasks.Preflight(context.Background(), req, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyEditor(context.Background(), old, "old-noauto-policy", preview.Confirmation, true, true, ""); err == nil || !strings.Contains(err.Error(), "EDITOR_POLICY_REVIEW_REQUIRED") {
		t.Fatal(err)
	}
	var params EditorParameters
	if err = json.Unmarshal(preview.Plan.Request.Parameters, &params); err != nil {
		t.Fatal(err)
	}
	params.Original[0].Fact = ""
	req = preview.Plan.Request
	req.Parameters, _ = json.Marshal(params)
	old, err = tasks.Preflight(context.Background(), req, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyEditor(context.Background(), old, "old-fact-policy", preview.Confirmation, true, true, ""); err == nil || !strings.Contains(err.Error(), "EDITOR_FACT_REVIEW_REQUIRED") {
		t.Fatal(err)
	}
	if len(p.calls) > 0 {
		t.Fatal("rejected policy wrote", p.calls)
	}
}

func TestEditorPendingPolicyAfterReviewStopsBeforeTableWrites(t *testing.T) {
	r, lp, _, tasks := runFixture(t)
	p := &policyFaultProvider{layoutProvider: lp}
	s := New(r, tasks, p)
	s.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/test", nil })
	drafts := twoCreates()
	for i := range drafts {
		if drafts[i].Kind == "create" {
			drafts[i].NoMount = true
			drafts[i].MountPoint = ""
		}
	}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	p.pending = true
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "pending-policy-after-review", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "failed" || len(p.calls) != 0 {
		t.Fatal("pending policy allowed table or format effects", result, p.calls)
	}
}
