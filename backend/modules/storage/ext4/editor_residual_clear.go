package ext4

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// A signature in an unallocated GPT range is reviewed in the signed plan and
// checked again before the first table write. The new node must expose that
// same filesystem and UUID before subsequent metadata or content writes.
func (w *editorRun) knownReviewedResidual(s inventory.Snapshot, op EditorOperation, block inventory.Resource) bool {
	if w.p.BeforeMBR != nil || op.Kind != "create" || op.Residual == nil || op.Residual.Bounds != op.Bounds || block.Filesystem != op.Residual.Filesystem {
		return false
	}
	fs, ok := filesystem(s, block)
	return ok && fs.Filesystem == op.Residual.Filesystem && fs.Identity.Reliable && strings.EqualFold(fs.Identity.UUID, op.Residual.UUID) && strings.EqualFold(block.Details["filesystemUUID"], op.Residual.UUID)
}

// A deleted ext4 partition can reappear at the same start when its replacement
// node is created. Its original filesystem UUID is part of the reviewed delete
// operation even if the unallocated-range probe did not report a residual.
func (w *editorRun) knownDeletedExt4(s inventory.Snapshot, op EditorOperation, block inventory.Resource) bool {
	if w.p.BeforeMBR != nil || op.Kind != "create" || block.Filesystem != "ext4" {
		return false
	}
	fs, ok := filesystem(s, block)
	if !ok || fs.Filesystem != "ext4" || !fs.Identity.Reliable || !strings.EqualFold(block.Details["filesystemUUID"], fs.Identity.UUID) || !contains(op.OldUUIDs, fs.Identity.UUID) {
		return false
	}
	for _, old := range w.p.Operations {
		if old.Kind == "delete" && old.Original != nil && old.Original.Filesystem == "ext4" && old.Bounds.Start == op.Bounds.Start && contains(op.DependsOn, old.ID) && contains(old.OldUUIDs, fs.Identity.UUID) {
			return true
		}
	}
	return false
}

func (w *editorRun) clearBtrfsResidual(ctx context.Context, s inventory.Snapshot, op EditorOperation, block inventory.Resource) (inventory.Snapshot, inventory.Resource, error) {
	if op.Residual == nil || op.Residual.Filesystem != "btrfs" || !w.knownReviewedResidual(s, op, block) {
		return s, block, errors.New("EDITOR_UNEXPECTED_SIGNATURE")
	}
	fs, _ := filesystem(s, block)
	req := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return s, block, err
	}
	intent := BlockIntent{Source: block, Request: req, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: s.UsageRevision, ClearFilesystemUUID: fs.Identity.UUID}
	if err = w.m.provider.RunBlock(ctx, "清除已确认新分区内的旧 Btrfs 签名", "clear-btrfs", intent); err != nil {
		return s, block, err
	}
	return w.finishClearedResidual(ctx, s, block)
}
