package ext4

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// A Btrfs signature inside an unallocated GPT range is reviewed in the
// signed plan and checked again before the first table write. The new node
// must expose that same filesystem and UUID before its signatures are cleared.
func (w *editorRun) knownBtrfsResidual(s inventory.Snapshot, op EditorOperation, block inventory.Resource) bool {
	if w.p.BeforeMBR != nil || op.Kind != "create" || op.Residual == nil || op.Residual.Filesystem != "btrfs" || op.Residual.Bounds != op.Bounds || block.Filesystem != "btrfs" {
		return false
	}
	fs, ok := filesystem(s, block)
	return ok && fs.Filesystem == "btrfs" && fs.Identity.Reliable && strings.EqualFold(fs.Identity.UUID, op.Residual.UUID) && strings.EqualFold(block.Details["filesystemUUID"], op.Residual.UUID)
}

func (w *editorRun) clearBtrfsResidual(ctx context.Context, s inventory.Snapshot, op EditorOperation, block inventory.Resource) (inventory.Snapshot, inventory.Resource, error) {
	if !w.knownBtrfsResidual(s, op, block) {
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
