package ext4

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// This is target geometry, not evidence of an empty disk. Only BeforeMBR
// authorizes the destructive transition; no empty: digest is manufactured.
func plannedRebuildGPT(source MBR) GPT {
	entries := uint64(16384) / source.Sector
	return GPT{Sector: source.Sector, Total: source.Total, First: 2 + entries, Last: source.Total - 2 - entries, Count: 128, EntrySize: 128, EntryStart: 2, BackupEntries: source.Total - 1 - entries, Entries: make([]byte, 16384), Digest: "planned-gpt:" + digest([]uint64{source.Sector, source.Total})}
}

func validateMBRDrafts(s inventory.Snapshot, diskID string, drafts []EditorDraft) error {
	remaining := map[string]bool{}
	for _, r := range editorSubtree(s, diskID) {
		if r.Kind == "partition" {
			remaining[r.ID] = true
		}
	}
	gpt := false
	for _, d := range drafts {
		switch d.Kind {
		case "delete":
			if gpt || !remaining[d.ResourceID] {
				return errors.New("MBR_DELETE_ALL_REQUIRED: 先逐项安排删除全部原分区")
			}
			delete(remaining, d.ResourceID)
		case "gpt":
			if gpt || len(remaining) != 0 || d.ResourceID != "" || d.StartSector != "" || d.Bytes != "" || d.MountPoint != "" || d.Purpose != "" || d.AlignmentMiB != 0 || d.PartitionName != "" || d.NoMount {
				return errors.New("MBR_GPT_STAGE_INVALID: 必须明确安排一次GPT重建")
			}
			gpt = true
		case "create":
			if !gpt {
				return errors.New("MBR_GPT_STAGE_REQUIRED: 先安排GPT，再规划新分区")
			}
		default:
			return errors.New("MBR_OPERATION_UNSUPPORTED: 仅支持明确删除全部原分区后重建")
		}
	}
	if !gpt || len(remaining) != 0 {
		return errors.New("MBR_GPT_STAGE_REQUIRED: 先删除全部原分区，再安排GPT")
	}
	return nil
}

func validateSignedMBRLayout(p EditorParameters, req writeguard.Request) error {
	invalid := errors.New("MBR_PLAN_REVIEW_REQUIRED: 请重新核对原MBR与完整GPT重建方案")
	source := p.BeforeMBR
	if source == nil || !p.Scope.RebuildGPT || p.Scope.RangeID != "" || p.Scope.DiskID != p.Parent.ID || len(p.Scope.Baseline) != 64 || source.Sector != 512 && source.Sector != 4096 || source.Total < 24*1024*1024/source.Sector || source.Total > uint64(^uint64(0)>>1)/source.Sector || len(source.Partitions) > 4 || p.TargetGPT == nil || p.Before.Digest != "" || len(p.BeforeEntries) != 0 || req.MBRRebuild == nil || req.MBRRebuild.DiskID != p.Parent.ID || req.MBRRebuild.Digest != source.Digest || len(req.MBRRebuild.Partitions) != len(source.Partitions) {
		return invalid
	}
	if digest(p.TargetGPT) != digest(plannedRebuildGPT(*source)) {
		return invalid
	}
	remaining := map[uint32]MBRPartition{}
	for _, part := range source.Partitions {
		if part.Number < 1 || part.Number > 4 || !part.filesystemMatches(part.Filesystem) || !dataFilesystemUUID(part.Filesystem, part.UUID) {
			return invalid
		}
		if _, exists := remaining[part.Number]; exists {
			return invalid
		}
		remaining[part.Number] = part
	}
	gpt := false
	for _, op := range p.Operations {
		switch op.Kind {
		case "delete":
			part, exists := remaining[op.Number]
			if gpt || !exists || op.Original == nil || op.Bounds != part.Bounds || op.Original.Filesystem != part.Filesystem || !strings.EqualFold(op.Original.Identity.UUID, fmt.Sprintf("%08x-%02x", source.Signature, part.Number)) || len(op.OldUUIDs) != 1 || !strings.EqualFold(op.OldUUIDs[0], part.UUID) {
				return invalid
			}
			claim, exists := req.MBRRebuild.Partitions[op.Original.ID]
			if !exists || claim.Number != op.Number || claim.Type != part.Filesystem || !strings.EqualFold(claim.UUID, part.UUID) {
				return invalid
			}
			delete(remaining, op.Number)
		case "gpt":
			if gpt || len(remaining) != 0 || op.Original != nil || op.Number != 0 || op.ExpectedPath != p.Parent.CurrentPath || op.Owner != nil || len(op.OldUUIDs) != 0 || op.NoMount || op.MountPoint != "" {
				return invalid
			}
			gpt = true
		case "create":
			if !gpt {
				return invalid
			}
		default:
			return invalid
		}
	}
	if !gpt || len(remaining) != 0 {
		return invalid
	}
	return nil
}

func mbrAuthorization(s inventory.Snapshot, disk inventory.Resource, table MBR) (*writeguard.MBRRebuild, error) {
	resources, err := checkMBRRebuild(s, disk, table, false)
	if err != nil {
		return nil, err
	}
	proof := &writeguard.MBRRebuild{DiskID: disk.ID, Digest: table.Digest, Partitions: map[string]writeguard.MBRFilesystem{}}
	for _, r := range resources {
		if r.Kind == "partition" {
			n, _ := integer(r.Details["partitionNumber"])
			proof.Partitions[r.ID] = writeguard.MBRFilesystem{Number: uint32(n), Type: r.Filesystem, UUID: r.Details["filesystemUUID"]}
		}
	}
	return proof, nil
}

func retainedMBR(before, after MBR, removed uint32) error {
	if before.Sector != after.Sector || before.Total != after.Total || before.Signature != after.Signature || len(before.Partitions) != len(after.Partitions)+1 {
		return errors.New("MBR_DELETE_RESULT_MISMATCH")
	}
	found := false
	for _, part := range before.Partitions {
		if part.Number == removed {
			found = true
			continue
		}
		retained := false
		for _, actual := range after.Partitions {
			if actual == part {
				retained = true
			}
		}
		if !retained {
			return errors.New("MBR_UNREVIEWED_CHANGE")
		}
	}
	for _, part := range after.Partitions {
		if part.Number == removed {
			return errors.New("MBR_DELETE_NOT_OBSERVED")
		}
	}
	if !found {
		return errors.New("MBR_DELETE_TARGET_MISSING")
	}
	return nil
}

func (w *editorRun) rebuildMBR(ctx context.Context) error {
	probe, ok := w.m.provider.(mbrReader)
	if !ok || w.mbr == nil {
		return errors.New("MBR_SOURCE_UNVERIFIED")
	}
	for _, op := range w.p.Operations {
		if op.Kind != "delete" {
			continue
		}
		if err := w.runTable(ctx, *op.Original, "--script", w.p.Parent.CurrentPath, "rm", fmt.Sprint(op.Number)); err != nil {
			return err
		}
		after, err := probe.MBR(ctx, w.p.Parent)
		if err != nil {
			return err
		}
		if err = retainedMBR(*w.mbr, after, op.Number); err != nil {
			return err
		}
		w.mbr = &after
		for _, r := range editorSubtree(inventory.Snapshot{Resources: originalResources(w.p.Original)}, op.Original.ID) {
			delete(w.expected, r.ID)
		}
		if err = w.m.wait(ctx, "等待内核移除原MBR分区", func(s inventory.Snapshot) (bool, error) {
			_, exists := s.Resource(op.Original.ID)
			return sourceFresh(s, "blocks") && !exists, nil
		}); err != nil {
			return err
		}
		current := w.m.reader.Snapshot(ctx, true)
		parent, _ := current.Resource(w.p.Parent.ID)
		w.expected[parent.ID] = editorFact(parent)
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
	}
	if len(w.mbr.Partitions) != 0 {
		return errors.New("MBR_DELETE_ALL_REQUIRED")
	}
	if err := w.runTable(ctx, w.p.Parent, "--script", w.p.Parent.CurrentPath, "mklabel", "gpt"); err != nil {
		return err
	}
	table, err := w.m.provider.GPT(ctx, w.p.Parent)
	if err != nil {
		return err
	}
	parts, err := table.Partitions()
	if err != nil || len(parts) != 0 || table.Sector != w.table.Sector || table.Total != w.table.Total || table.First != w.table.First || table.Last != w.table.Last || table.Count != w.table.Count || table.EntrySize != w.table.EntrySize {
		return errors.New("EDITOR_NEW_GPT_MISMATCH")
	}
	w.mbr, w.table = nil, table
	s := w.m.reader.Snapshot(ctx, true)
	parent, _ := s.Resource(w.p.Parent.ID)
	w.expected[parent.ID] = editorFact(parent)
	_, err = w.check(ctx, nil)
	return err
}
