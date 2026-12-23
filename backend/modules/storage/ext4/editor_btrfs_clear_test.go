package ext4

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type btrfsClearProvider struct{ *editorProvider }

func (p *btrfsClearProvider) BeginEditor(ctx context.Context, _ string, _ []string) (context.Context, func() error, error) {
	return context.WithValue(ctx, editorExecutionKey{}, true), func() error { return nil }, nil
}

func (p *btrfsClearProvider) EnsureNoAutoMountFilesystem(ctx context.Context, uuid, target, filesystem string) (bool, error) {
	if filesystem != "btrfs" {
		return false, errors.New("wrong filesystem policy")
	}
	return p.EnsureNoAutoMount(ctx, uuid, target)
}

func (p *btrfsClearProvider) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	if tool != "clear-btrfs" {
		return p.editorProvider.RunBlock(ctx, phase, tool, intent, args...)
	}
	if err := validateEditorClearCommand(ctx, tool, intent, args); err != nil {
		return err
	}
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	p.calls = append(p.calls, "clear-btrfs")
	for i := range p.reader.s.Resources {
		if p.reader.s.Resources[i].ID == intent.Source.ID {
			p.reader.s.Resources[i].Filesystem = ""
			p.reader.s.Resources[i].Revision = "part-clear"
		}
	}
	p.reader.s.Resources = append([]inventory.Resource(nil), p.reader.s.Resources[:2]...)
	return nil
}

func TestEditorClearBtrfsKeepsPartition(t *testing.T) {
	ctx := context.Background()
	r, base, _, tasks := editorFixture(t, false)
	r.s.Resources[1].Filesystem = "btrfs"
	r.s.Resources[2].Filesystem = "btrfs"
	r.s.Resources[2].Owner = "unknown"
	r.s.UsageRevision = inventory.UsageRevision(r.s.UsageFacts)
	p := &btrfsClearProvider{editorProvider: base}
	s := New(r, tasks, p)
	s.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/sdb1", nil })
	status, err := s.InspectEditor(ctx, EditorScope{DiskID: "disk", RangeID: "part"}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	draft := EditorDraft{ID: "clear", Kind: "format", ResourceID: "part", Purpose: "files", Filesystem: "none", NoMount: true}
	preview, err := s.PreflightEditor(ctx, *status.Ready, []EditorDraft{draft}, true)
	if err != nil || len(preview.Operations) != 1 || preview.Operations[0].Filesystem != "none" || len(p.calls) != 0 {
		t.Fatal("clear plan", err, p.calls)
	}
	if _, err = s.PreflightEditor(ctx, *status.Ready, nil, true); err == nil {
		t.Fatal("empty plan should not clear a filesystem")
	}
	task, err := s.ApplyEditor(ctx, preview.Plan, "clear-btrfs-test", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal("clear task", result.State, result.Error, result.Steps)
	}
	part, ok := r.s.Resource("part")
	if !ok || part.Filesystem != "" || part.Extent == nil || len(r.s.Resources) != 2 || !strings.Contains(strings.Join(p.calls, ","), "clear-btrfs") {
		t.Fatal("clear did not preserve an unformatted partition", part, p.calls)
	}
}

func TestEditorClearCommandRejectsUnboundInvocation(t *testing.T) {
	intent := BlockIntent{}
	if err := validateEditorClearCommand(context.Background(), "clear-btrfs", intent, nil); err == nil {
		t.Fatal("unbound Btrfs clear was allowed")
	}
}
