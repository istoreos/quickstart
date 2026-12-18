package ext4

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type mbrLayoutProvider struct {
	*layoutProvider
	source          *mbrEditorProvider
	effects         []string
	busyAfterDelete bool
	residual        *inventory.Resource
}

func (p *mbrLayoutProvider) MBR(ctx context.Context, disk inventory.Resource) (MBR, error) {
	return p.source.MBR(ctx, disk)
}
func (p *mbrLayoutProvider) EnsureNoAutoMountFilesystem(ctx context.Context, uuid, target, fs string) (bool, error) {
	return p.source.EnsureNoAutoMountFilesystem(ctx, uuid, target, fs)
}
func (p *mbrLayoutProvider) BeginEditor(ctx context.Context, names []string) (context.Context, func(), error) {
	return context.WithValue(ctx, editorExecutionKey{}, true), func() {}, nil
}
func (p *mbrLayoutProvider) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	if err := validateMBRCommand(ctx, tool, intent, args); err != nil {
		return err
	}
	s := p.reader.Snapshot(ctx, true)
	if err := verifyBlockScope(s, intent); err != nil {
		return err
	}
	if intent.MBRDigest != "" {
		actual, err := p.MBR(ctx, intent.Source)
		if err != nil || actual.Digest != intent.MBRDigest {
			return errors.New("MBR_CHANGED_AFTER_OPEN")
		}
		if _, err = checkMBRRebuild(s, intent.Source, actual, false); err != nil {
			return err
		}
	}
	if err := p.layoutProvider.RunBlock(ctx, phase, tool, intent, args...); err != nil {
		return err
	}
	p.effects = append(p.effects, tool+" "+strings.Join(args, " "))
	if p.residual != nil && tool == "parted" && strings.Contains(strings.Join(args, " "), " mkpart ") {
		p.reader.mu.Lock()
		for i := range p.reader.s.Resources {
			block := &p.reader.s.Resources[i]
			if block.Kind != "partition" {
				continue
			}
			block.Filesystem = p.residual.Filesystem
			block.Details["filesystemUUID"] = p.residual.Identity.UUID
			fs := *p.residual
			fs.ID = "residual:" + block.ID
			fs.Parents = []string{block.ID}
			fs.CurrentPath = block.CurrentPath
			fs.Identity.Key = block.Identity.Key
			p.reader.s.Resources = append(p.reader.s.Resources, fs)
			break
		}
		p.reader.mu.Unlock()
	}
	if p.busyAfterDelete && strings.Contains(strings.Join(args, " "), " rm ") {
		p.idleErr = errors.New("PROCESS_BUSY")
	}
	return nil
}

func (p *mbrLayoutProvider) ClearHeader(ctx context.Context, intent BlockIntent) error {
	if err := validateFilesystemReplacementCommand(ctx, "clear-header", intent); err != nil {
		return err
	}
	if err := verifyBlockScope(p.reader.Snapshot(ctx, true), intent); err != nil {
		return err
	}
	if p.fail == "clear-header" {
		return errors.New("injected clear-header")
	}
	p.reader.mu.Lock()
	defer p.reader.mu.Unlock()
	out := []inventory.Resource{}
	for _, r := range p.reader.s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == intent.Source.ID {
			continue
		}
		if r.ID == intent.Source.ID {
			r.Filesystem = ""
			delete(r.Details, "filesystemUUID")
			r.Revision = "cleared-header"
		}
		out = append(out, r)
	}
	p.reader.s.Resources = out
	p.effects = append(p.effects, "clear-header "+intent.Source.CurrentPath)
	p.calls = append(p.calls, "clear-header")
	return nil
}

func TestMBRLayoutHandlesOnlyVerifiedOldSignatureAtReusedGPTStart(t *testing.T) {
	r, p, service, tasks, _ := mbrLayoutFixture(t, "vfat")
	p.residual = &r.s.Resources[2]
	bounds := Bounds{8192, 73727}
	r.s.Resources[1].Extent = ptrExtent(extent(bounds, 512))
	r.s.Resources[1].Details["kernelStart512"] = "8192"
	r.s.Resources[1].Details["kernelLength512"] = "65536"
	bytes := "33554432"
	r.s.Resources[1].Capacity.BlockBytes = &bytes
	p.parts[1] = bounds
	view, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RebuildGPT: true}, true)
	if err != nil || view.Ready == nil {
		t.Fatal(view, err)
	}
	preview, err := service.PreflightEditor(context.Background(), *view.Ready, mbrRebuildDrafts(), true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.ApplyEditor(context.Background(), preview.Plan, "mbr-reused-vfat-signature", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatalf("task state=%s error=%s steps=%+v effects=%v", result.State, result.Error, result.Steps, p.effects)
	}
	if len(p.effects) != 5 || !strings.HasPrefix(p.effects[3], "clear-header ") || !strings.HasPrefix(p.effects[4], "mkfs.ext4 ") {
		t.Fatal("known residual did not use the original bounded clear then format", p.effects)
	}
}

func TestMBRLayoutClearsKnownVFATBeforeGuardedNameBoundary(t *testing.T) {
	r, p, service, tasks, _ := mbrLayoutFixture(t, "vfat")
	p.residual = &r.s.Resources[2]
	bounds := Bounds{8192, 73727}
	r.s.Resources[1].Extent = ptrExtent(extent(bounds, 512))
	r.s.Resources[1].Details["kernelStart512"] = "8192"
	r.s.Resources[1].Details["kernelLength512"] = "65536"
	bytes := "33554432"
	r.s.Resources[1].Capacity.BlockBytes = &bytes
	p.parts[1] = bounds
	p.fail = "gpt-name" // Stop at the native name boundary; never simulate a name write.
	drafts := mbrRebuildDrafts()
	drafts[2].PartitionName = "MBR 与照片"
	view, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RebuildGPT: true}, true)
	if err != nil || view.Ready == nil {
		t.Fatal(view, err)
	}
	preview, err := service.PreflightEditor(context.Background(), *view.Ready, drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.ApplyEditor(context.Background(), preview.Plan, "mbr-named-reused-vfat", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	reachedName := false
	for _, step := range result.Steps {
		reachedName = reachedName || strings.Contains(step.Error, "injected gpt-name")
	}
	if result.State != "failed" || !reachedName || len(p.effects) != 4 || !strings.HasPrefix(p.effects[3], "clear-header ") {
		t.Fatalf("known residual must clear before the guarded name boundary; steps=%+v effects=%v", result.Steps, p.effects)
	}
	for _, call := range p.calls {
		if strings.HasPrefix(call, "mkfs.ext4 ") {
			t.Fatal("name failure must stop before format", p.calls)
		}
	}
}

func mbrLayoutFixture(t *testing.T, fs string) (*fakeReader, *mbrLayoutProvider, *Service, *execution.Manager, execution.Plan) {
	t.Helper()
	r, ep, _, tasks := mbrEditorFixture(t, fs, false)
	r.s.UsageRevision = usageHash()
	lp := &mbrLayoutProvider{layoutProvider: &layoutProvider{editorProvider: ep.editorProvider}, source: ep}
	service := New(r, tasks, lp)
	service.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/planned", nil })
	view, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RebuildGPT: true}, true)
	if err != nil || view.Ready == nil {
		t.Fatal(view, err)
	}
	return r, lp, service, tasks, *view.Ready
}

func mbrRebuildDrafts() []EditorDraft {
	return []EditorDraft{{ID: "delete-old", Kind: "delete", ResourceID: "part"}, {ID: "rebuild", Kind: "gpt"}, {ID: "new", Kind: "create", StartSector: "8192", Bytes: "33554432", Purpose: "files", NoMount: true}}
}

func TestMBRLayoutUsesOneOriginalTaskAndExistingGPTFilePhases(t *testing.T) {
	for _, fs := range []string{"ext4", "vfat", "ntfs", "exfat"} {
		t.Run(fs, func(t *testing.T) {
			r, p, service, tasks, ready := mbrLayoutFixture(t, fs)
			oldUUID, oldFiles := r.s.Resources[2].Identity.UUID, p.fileData
			preview, err := service.PreflightEditor(context.Background(), ready, mbrRebuildDrafts(), true)
			if err != nil || !preview.RebuildGPT || !preview.InitializeGPT || len(preview.Operations) != 3 || len(preview.Preserved) != 0 || preview.Confirmation != r.s.Resources[0].Name || len(p.calls) != 0 || p.fileData != oldFiles {
				t.Fatal("planning changed data or omitted explicit transition", preview, err, p.calls)
			}
			task, err := service.ApplyEditor(context.Background(), preview.Plan, "mbr-layout-"+fs, preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			if result := done(t, tasks, task.ID); result.State != "succeeded" {
				t.Fatalf("task state=%s error=%s steps=%+v effects=%v", result.State, result.Error, result.Steps, p.effects)
			}
			if len(p.effects) != 4 || !strings.Contains(p.effects[0], " rm 1") || !strings.Contains(p.effects[1], "mklabel gpt") || !strings.Contains(p.effects[2], "mkpart") || !strings.HasPrefix(p.effects[3], "mkfs.ext4 ") {
				t.Fatal("wrong effect order", p.effects)
			}
			s := r.Snapshot(context.Background(), true)
			if s.Resources[0].PartitionTable != "gpt" {
				t.Fatal("GPT transition missing")
			}
			found := false
			for _, resource := range s.Resources {
				if resource.Kind == "filesystem" {
					if resource.Filesystem != "ext4" || resource.Identity.UUID == oldUUID || len(resource.Mounts) != 0 {
						t.Fatal("new result did not remain an unmounted new EXT4", resource)
					}
					found = true
				}
			}
			if !found {
				t.Fatal("new filesystem missing")
			}
			count := len(p.effects)
			again, err := service.ApplyEditor(context.Background(), preview.Plan, "mbr-layout-"+fs, preview.Confirmation, true, true, "")
			if err != nil || again.ID != task.ID || len(p.effects) != count {
				t.Fatal("original task replayed", err)
			}
		})
	}
}

func TestMBRLayoutRejectsIncompleteOrderAndUnreviewedCapacityBeforeEffects(t *testing.T) {
	for name, mutate := range map[string]func([]EditorDraft) []EditorDraft{
		"no-delete":         func(d []EditorDraft) []EditorDraft { return d[1:] },
		"no-gpt":            func(d []EditorDraft) []EditorDraft { return []EditorDraft{d[0], d[2]} },
		"gpt-before-delete": func(d []EditorDraft) []EditorDraft { return []EditorDraft{d[1], d[0], d[2]} },
		"duplicate-gpt":     func(d []EditorDraft) []EditorDraft { extra := d[1]; extra.ID = "gpt2"; return append(d, extra) },
		"format-old":        func(d []EditorDraft) []EditorDraft { d[0].Kind = "format"; return d },
		"gpt-arguments":     func(d []EditorDraft) []EditorDraft { d[1].MountPoint = "/mnt/unreviewed"; return d },
		"head-reserved":     func(d []EditorDraft) []EditorDraft { d[2].StartSector = "0"; return d },
		"tail-reserved":     func(d []EditorDraft) []EditorDraft { d[2].StartSector = "245760"; d[2].Bytes = "16777216"; return d },
	} {
		t.Run(name, func(t *testing.T) {
			_, p, service, _, ready := mbrLayoutFixture(t, "ext4")
			if _, err := service.PreflightEditor(context.Background(), ready, mutate(mbrRebuildDrafts()), true); err == nil {
				t.Fatal("invalid rebuild accepted")
			}
			if len(p.calls) != 0 {
				t.Fatal("preflight wrote", p.calls)
			}
		})
	}
}

func TestMBRLayoutStopsAfterPartialDeleteAndDoesNotReplay(t *testing.T) {
	for _, stage := range []string{" rm ", "mklabel", "mkpart", "mkfs.ext4", "busy-after-delete"} {
		t.Run(stage, func(t *testing.T) {
			_, p, service, tasks, ready := mbrLayoutFixture(t, "ext4")
			preview, err := service.PreflightEditor(context.Background(), ready, mbrRebuildDrafts(), true)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "busy-after-delete" {
				p.busyAfterDelete = true
			} else {
				p.fail = stage
			}
			task, err := service.ApplyEditor(context.Background(), preview.Plan, "mbr-partial-"+strings.ReplaceAll(stage, " ", ""), preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			if done(t, tasks, task.ID).State != "failed" {
				t.Fatal("partial failure was hidden")
			}
			count := len(p.effects)
			_, err = service.ApplyEditor(context.Background(), preview.Plan, "mbr-partial-"+strings.ReplaceAll(stage, " ", ""), preview.Confirmation, true, true, "")
			if err != nil || len(p.effects) != count {
				t.Fatal("failed task replayed", err)
			}
			if stage == "busy-after-delete" && (count != 1 || !strings.Contains(p.effects[0], " rm 1")) {
				t.Fatal("continued after busy state", p.effects)
			}
		})
	}
}
