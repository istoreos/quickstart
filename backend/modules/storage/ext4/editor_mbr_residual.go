package ext4

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func validateFilesystemReplacementCommand(ctx context.Context, tool string, intent BlockIntent) error {
	p := intent.Request.FilesystemReplacement
	if p == nil {
		return nil
	}
	if ctx.Value(editorExecutionKey{}) != true || tool != "clear-header" || intent.GPTDigest == "" || intent.MBRDigest != "" || intent.Request.Action != "ordinary-editor-layout" || intent.Source.Kind != "partition" || intent.Source.ID != p.BlockID || len(intent.Source.Parents) != 1 || intent.Source.Parents[0] != p.DiskID {
		return errors.New("FILESYSTEM_REPLACEMENT_COMMAND_INVALID")
	}
	return nil
}

func (w *editorRun) knownMBRResidual(s inventory.Snapshot, op EditorOperation, block inventory.Resource) bool {
	if w.p.BeforeMBR == nil || block.Filesystem == "" || block.Filesystem == "ext4" {
		return false
	}
	fs, ok := filesystem(s, block)
	if !ok || !fs.Identity.Reliable || !contains(op.OldUUIDs, fs.Identity.UUID) || fs.Filesystem != block.Filesystem {
		return false
	}
	for _, old := range w.p.BeforeMBR.Partitions {
		if old.Bounds.Start == op.Bounds.Start && old.Filesystem == block.Filesystem && strings.EqualFold(old.UUID, fs.Identity.UUID) {
			return true
		}
	}
	return false
}

func (w *editorRun) clearMBRResidual(ctx context.Context, s inventory.Snapshot, op EditorOperation, block inventory.Resource) (inventory.Snapshot, inventory.Resource, error) {
	if !w.knownMBRResidual(s, op, block) {
		return s, block, errors.New("EDITOR_UNEXPECTED_SIGNATURE")
	}
	clearer, ok := w.m.provider.(interface {
		ClearHeader(context.Context, BlockIntent) error
	})
	if !ok {
		return s, block, errors.New("EDITOR_HEADER_CLEAR_UNAVAILABLE")
	}
	fs, _ := filesystem(s, block)
	proof := &writeguard.FilesystemReplacement{DiskID: w.p.Parent.ID, BlockID: block.ID, Type: fs.Filesystem, UUID: fs.Identity.UUID}
	req := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"partition"}, FilesystemReplacement: proof}
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return s, block, err
	}
	if err = clearer.ClearHeader(ctx, BlockIntent{Source: block, Request: req, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: s.UsageRevision}); err != nil {
		return s, block, err
	}
	return w.finishClearedResidual(ctx, s, block)
}

func (w *editorRun) finishClearedResidual(ctx context.Context, s inventory.Snapshot, block inventory.Resource) (inventory.Snapshot, inventory.Resource, error) {
	var current inventory.Snapshot
	err := w.m.wait(ctx, "核对已确认旧数据签名清除结果", func(actual inventory.Snapshot) (bool, error) {
		r, ok := actual.Resource(block.ID)
		if !sourceFresh(actual, "blocks") || !ok || r.Identity != block.Identity || r.CurrentPath != block.CurrentPath {
			return false, errors.New("EDITOR_RESIDUAL_SOURCE_CHANGED")
		}
		_, hasFS := filesystem(actual, r)
		if r.Filesystem != "" || hasFS {
			return false, nil
		}
		current = actual
		return true, nil
	})
	if err != nil {
		return s, block, err
	}
	for _, r := range editorSubtree(s, block.ID) {
		delete(w.expected, r.ID)
	}
	w.capture(current, block.ID)
	block, _ = current.Resource(block.ID)
	_, err = w.check(ctx, nil)
	return current, block, err
}
