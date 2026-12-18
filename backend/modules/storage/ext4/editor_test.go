package ext4

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type editorProvider struct {
	*fakeProvider
	idleErr, unmountErr error
}

func (p *editorProvider) EditorResiduals(context.Context, inventory.Resource, []Bounds) ([]EditorResidual, error) {
	return nil, nil
}

func (p *editorProvider) CheckIdle(context.Context, []inventory.Resource, bool) error {
	return p.idleErr
}
func (p *editorProvider) Unmount(ctx context.Context, path string) error {
	if p.unmountErr != nil {
		return p.unmountErr
	}
	return p.fakeProvider.Unmount(ctx, path)
}
func editorFixture(t *testing.T, mounted bool) (*fakeReader, *editorProvider, *Service, *execution.Manager) {
	t.Helper()
	r, p := mountedFixture()
	p.parts[1] = Bounds{2048, 200000}
	r.s.Resources[1].Details["partitionNumber"] = "1"
	r.s.Resources[1].Details["majorMinor"] = "7:1"
	r.s.Resources[1].Identity.UUID = "00000001-0000-0000-0000-000000000000"
	if mounted {
		r.s.Resources[1].Mounts = []string{"/mnt/data"}
		r.s.Resources[2].Mounts = []string{"/mnt/data"}
	}
	ep := &editorProvider{fakeProvider: p}
	tasks := execution.New(r, t.TempDir())
	s := New(r, tasks, ep)
	s.SetMountNamer(func(_ context.Context, path string) (string, error) { return "/mnt/" + filepath.Base(path), nil })
	return r, ep, s, tasks
}
func TestEditorPreparationRequiresActualUnmountAndDoesNotChangeFilesOrConfig(t *testing.T) {
	ctx := context.Background()
	r, p, s, tasks := editorFixture(t, true)
	status, err := s.InspectEditor(ctx, EditorScope{DiskID: "disk"}, true)
	if err != nil || status.Ready != nil || status.Unmount == nil {
		t.Fatal(status, err)
	}
	if len(status.Preparation) != 1 || status.Preparation[0].ResourceID != "part" || status.Preparation[0].State != "needs-unmount" {
		t.Fatalf("mounted editor preparation disagrees with its signed unmount preview: %+v", status.Preparation)
	}
	if len(p.calls) != 0 {
		t.Fatal("inspection wrote", p.calls)
	}
	oldGPT, _ := p.GPT(ctx, r.s.Resources[0])
	oldUUID := r.s.Resources[2].Identity.UUID
	oldFiles := p.fileData
	task, err := s.Apply(ctx, status.Unmount.Plan, "editor-unmount-test", status.Unmount.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result)
	}
	ready, err := s.InspectEditor(ctx, status.Scope, true)
	if err != nil || ready.Ready == nil {
		t.Fatal(ready, err)
	}
	if len(ready.Preparation) != 1 || ready.Preparation[0].ResourceID != "part" || ready.Preparation[0].State != "ready" {
		t.Fatalf("unmounted editor preparation disagrees with its ready plan: %+v", ready.Preparation)
	}
	after, _ := p.GPT(ctx, r.s.Resources[0])
	if after.Digest != oldGPT.Digest || p.fileData != oldFiles || r.s.Resources[2].Identity.UUID != oldUUID || strings.Join(p.calls, ",") != "unmount" {
		t.Fatal("unmount modified data/config", p.calls)
	}
	if _, err = s.validateReady(ctx, *ready.Ready, true); err != nil {
		t.Fatal(err)
	}
	r.s.Resources[1].Mounts = []string{"/mnt/remounted"}
	if _, err = s.validateReady(ctx, *ready.Ready, true); err == nil {
		t.Fatal("remount retained readiness")
	}
}
func TestEditorPreparationRejectsFailureUnknownOwnerAndChangedIdentity(t *testing.T) {
	ctx := context.Background()
	t.Run("failed-unmount", func(t *testing.T) {
		_, p, s, tasks := editorFixture(t, true)
		status, err := s.InspectEditor(ctx, EditorScope{DiskID: "disk"}, true)
		if err != nil {
			t.Fatal(err)
		}
		p.unmountErr = errors.New("busy")
		task, err := s.Apply(ctx, status.Unmount.Plan, "editor-unmount-failed", status.Unmount.Confirmation, true, true)
		if err != nil {
			t.Fatal(err)
		}
		if done(t, tasks, task.ID).State != "failed" {
			t.Fatal("unexpected success")
		}
		next, err := s.InspectEditor(ctx, status.Scope, true)
		if err != nil || next.Ready != nil || next.Unmount == nil {
			t.Fatal(next, err)
		}
	})
	for _, test := range []struct {
		name   string
		mutate func(*fakeReader, *editorProvider)
	}{
		{"unknown-check", func(r *fakeReader, p *editorProvider) { p.idleErr = errors.New("OCCUPANCY_UNKNOWN") }},
		{"busy-process", func(r *fakeReader, p *editorProvider) { p.idleErr = errors.New("PROCESS_BUSY") }},
		{"namespace", func(r *fakeReader, p *editorProvider) { p.idleErr = errors.New("NAMESPACE_MOUNTED") }},
		{"system-whole", func(r *fakeReader, p *editorProvider) { r.s.Resources[0].Protected = true }},
		{"owner", func(r *fakeReader, p *editorProvider) { r.s.Resources[1].Owner = "incus" }},
		{"holders-unknown", func(r *fakeReader, p *editorProvider) { r.s.Resources[1].Details["holdersState"] = "unknown" }},
		{"whole-fs", func(r *fakeReader, p *editorProvider) { r.s.Resources[0].Filesystem = "ext4" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, p, s, _ := editorFixture(t, false)
			test.mutate(r, p)
			if _, err := s.InspectEditor(ctx, EditorScope{DiskID: "disk"}, true); err == nil {
				t.Fatal("unsafe readiness")
			}
			if len(p.calls) != 0 {
				t.Fatal(p.calls)
			}
		})
	}
	r, _, s, _ := editorFixture(t, false)
	ready, err := s.InspectEditor(ctx, EditorScope{DiskID: "disk"}, true)
	if err != nil {
		t.Fatal(err)
	}
	r.s.Resources[0].Identity.Key = "replacement"
	if _, err = s.InspectEditor(ctx, ready.Scope, true); err == nil {
		t.Fatal("silently rebound to replacement")
	}
}
func TestEditorSystemScopeAndBackendMountNaming(t *testing.T) {
	ctx := context.Background()
	r, p, s, _ := editorFixture(t, false)
	r.s.Resources[0].Protected = true
	r.s.Resources[0].Owner = "system"
	status, err := s.InspectEditor(ctx, EditorScope{DiskID: "disk", RangeID: "part"}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	s.SetMountNamer(func(_ context.Context, path string) (string, error) {
		if path != "/dev/sdb1" {
			t.Fatal(path)
		}
		return "/mnt/backend-rule", nil
	})
	path, err := s.RecommendedMount(ctx, "part")
	if err != nil || path != "/mnt/backend-rule" {
		t.Fatal(path, err)
	}
	if len(p.calls) != 0 {
		t.Fatal(p.calls)
	}
}
func TestIdleProbeReadsOtherNamespacesAndFailsOnMalformedEvidence(t *testing.T) {
	root := t.TempDir()
	pid := filepath.Join(root, "100")
	if err := os.MkdirAll(filepath.Join(pid, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pid, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := []inventory.Resource{{Kind: "partition", Details: map[string]string{"majorMinor": "8:17"}}}
	write("mountinfo", "1 0 8:17 / /other rw - ext4 /dev/sdb1 rw\n")
	if err := checkProcIdle(context.Background(), root, r, false); err == nil || !strings.Contains(err.Error(), "NAMESPACE_MOUNTED") {
		t.Fatal(err)
	}
	write("mountinfo", "")
	write("maps", "7f000-7ffff rw-p 00000000 08:11 42 /deleted-file\n")
	if err := checkProcIdle(context.Background(), root, r, false); err == nil || !strings.Contains(err.Error(), "PROCESS_BUSY") {
		t.Fatal(err)
	}
	write("maps", "")
	if err := checkProcIdle(context.Background(), root, r, false); err != nil {
		t.Fatal(err)
	}
	write("mountinfo", "garbled")
	if err := checkProcIdle(context.Background(), root, r, false); err == nil {
		t.Fatal("malformed evidence accepted")
	}
}

func TestOnlyConfirmedReleasedProcessCanBeIgnored(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "status")
	for _, state := range []string{"Z", "X", "R", "S"} {
		if err := os.WriteFile(path, []byte("State:\t"+state+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if releasedProcess(base, syscall.EINVAL) != (state == "Z" || state == "X") {
			t.Fatal(state)
		}
		if releasedProcess(base, os.ErrPermission) {
			t.Fatal("permission failure was ignored")
		}
	}
}

func (p *editorProvider) UnmountFilesystem(ctx context.Context, r inventory.Resource, path string, b writeguard.FilesystemBinding) error {
	return p.Unmount(ctx, path)
}
