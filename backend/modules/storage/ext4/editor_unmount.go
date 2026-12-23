package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Only editor preparation can aggregate more than 16 operations. This marker
// is signed with the complete plan, never accepted as an unsigned draft flag.
// The single parent target retains the existing global 32-target guard; each
// filesystem still has its own ordinary binding and is checked before unmount.
func validateOperations(p Parameters) error {
	if p.MBRPreparation != nil {
		return validateMBRUnmount(p)
	}
	for _, op := range p.Operations {
		if op.EditorMBR != nil || op.FilesystemBinding != nil && op.FilesystemBinding.Filesystem != "" && !dataMountKind(op.Kind) {
			return errors.New("MBR_UNMOUNT_SCOPE_INVALID")
		}
	}
	if p.EditorPreparation == nil {
		if len(p.Operations) == 0 || len(p.Operations) > 16 {
			return errors.New("INVALID_OPERATIONS")
		}
		return nil
	}
	scope := p.EditorPreparation
	if scope.DiskID == "" || scope.RangeID != "" || len(scope.Baseline) != 64 || len(p.Operations) <= 16 || len(p.Operations) > editorPartitionLimit {
		return errors.New("EDITOR_UNMOUNT_SCOPE_INVALID")
	}
	seen := map[string]bool{}
	for _, op := range p.Operations {
		if op.Kind != "unmount" || op.Parent.ID != scope.DiskID || op.Resource.Kind != "partition" || len(op.Resource.Parents) != 1 || op.Resource.Parents[0] != scope.DiskID || op.MountPoint == "" || op.FilesystemBinding == nil || op.FilesystemBinding.BlockID != op.Resource.ID || op.FilesystemBinding.DiskID != scope.DiskID || op.FilesystemBinding.UUID != op.FSUUID || op.FilesystemBinding.MountRecords == "" || seen[op.Resource.ID] {
			return errors.New("EDITOR_UNMOUNT_SCOPE_INVALID")
		}
		seen[op.Resource.ID] = true
	}
	return nil
}

func validateMBRUnmount(p Parameters) error {
	scope := p.MBRPreparation
	if scope == nil || p.EditorPreparation != nil || !scope.RebuildGPT || scope.DiskID == "" || scope.RangeID != "" || len(scope.Baseline) != 64 || len(p.Operations) == 0 || len(p.Operations) > 4 {
		return errors.New("MBR_UNMOUNT_SCOPE_INVALID")
	}
	seen := map[string]bool{}
	for _, op := range p.Operations {
		b := op.FilesystemBinding
		if op.Kind != "unmount" || op.Parent.ID != scope.DiskID || op.EditorMBR == nil || op.EditorMBR.DiskID != scope.DiskID || len(op.EditorMBR.Digest) != 64 || op.Resource.Kind != "partition" || len(op.Resource.Parents) != 1 || op.Resource.Parents[0] != scope.DiskID || op.MountPoint == "" || b == nil || b.Filesystem == "" || b.BlockID != op.Resource.ID || b.DiskID != scope.DiskID || b.UUID != op.FSUUID || b.MountRecords == "" || seen[op.Resource.ID] {
			return errors.New("MBR_UNMOUNT_SCOPE_INVALID")
		}
		claim, ok := op.EditorMBR.Partitions[op.Resource.ID]
		if !ok || claim.Type != b.Filesystem || claim.UUID != b.UUID || claim.Number < 1 || claim.Number > 4 || digest(op.EditorMBR) != digest(p.Operations[0].EditorMBR) {
			return errors.New("MBR_UNMOUNT_SCOPE_INVALID")
		}
		seen[op.Resource.ID] = true
	}
	return nil
}

func (m *Service) preflightEditorUnmount(ctx context.Context, scope EditorScope, drafts []Draft, allowed bool) (Preview, error) {
	var impacts []Impact
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		current, resources, req, err := m.editorScope(ctx, s, scope)
		if err != nil {
			return req, err
		}
		if err = m.editorIdle(ctx, resources, true); err != nil {
			return req, err
		}
		mounted := map[string]bool{}
		for _, r := range resources {
			if r.Kind == "filesystem" && len(r.Mounts) > 0 {
				mounted[r.ID] = true
			}
		}
		if len(mounted) != len(drafts) {
			return req, errors.New("EDITOR_MOUNT_STATE_CHANGED: 请重新核对挂载范围")
		}
		for _, draft := range drafts {
			if draft.Kind != "unmount" || !mounted[draft.ResourceID] {
				return req, errors.New("EDITOR_UNMOUNT_SCOPE_INVALID")
			}
			delete(mounted, draft.ResourceID)
		}
		p := Parameters{EditorPreparation: &current}
		for start := 0; start < len(drafts); start += 16 {
			end := start + 16
			if end > len(drafts) {
				end = len(drafts)
			}
			part, result, e := m.compile(ctx, s, drafts[start:end], true)
			if e != nil {
				return req, e
			}
			ops, e := decodeParameters(execution.Plan{Request: part})
			if e != nil {
				return req, e
			}
			for _, op := range ops.Operations {
				op.Resource = editorResource(op.Resource)
				op.Parent = editorResource(op.Parent)
				p.Operations = append(p.Operations, op)
			}
			impacts = append(impacts, result...)
		}
		if err = validateOperations(p); err != nil {
			return req, err
		}
		req.Action = "ordinary-ext4"
		req.Capabilities = []string{"mount", "ext4-mount"}
		req.Parameters, err = json.Marshal(p)
		return req, err
	})
	if err != nil {
		return Preview{}, err
	}
	p, err := decodeParameters(plan)
	if err != nil {
		return Preview{}, err
	}
	steps, err := m.build(p)
	if err != nil {
		return Preview{}, err
	}
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.Name)
	}
	return Preview{plan, impacts, names, confirmation(p)}, nil
}

// Reuse the ordinary 16-operation workflow inside one task. Only read checks
// are grouped: the native provider still journals each effect before unmount.
// This retains the engine's 64 outer-step and 512 durable-record boundaries.
func (m *Service) buildEditorUnmount(p Parameters) ([]execution.Step, error) {
	if err := validateOperations(p); err != nil {
		return nil, err
	}
	steps := []execution.Step{{Name: "核对整盘卸载准备范围", Run: func(ctx context.Context) error {
		s := m.reader.Snapshot(ctx, true)
		_, resources, _, err := m.editorScope(ctx, s, *p.EditorPreparation)
		if err != nil {
			return err
		}
		return m.editorIdle(ctx, resources, true)
	}}}
	for start := 0; start < len(p.Operations); start += 16 {
		end := start + 16
		if end > len(p.Operations) {
			end = len(p.Operations)
		}
		group, err := m.buildPhase(Parameters{Operations: p.Operations[start:end]}, "all")
		if err != nil {
			return nil, err
		}
		steps = append(steps, execution.Step{Name: fmt.Sprintf("卸载第 %d–%d 项并核实结果", start+1, end), Run: func(ctx context.Context) error {
			for _, step := range group {
				if err := step.Run(ctx); err != nil {
					return err
				}
			}
			return nil
		}})
	}
	return steps, nil
}
