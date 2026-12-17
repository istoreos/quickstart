package writeguard

import (
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// MBRRebuild binds only ordinary primary data partitions to an explicitly
// destructive editor plan. The native executor must additionally verify this
// exact raw digest from its pinned disk before deleting a slot or making GPT.
type MBRRebuild struct {
	DiskID     string                   `json:"diskId"`
	Digest     string                   `json:"digest"`
	Partitions map[string]MBRFilesystem `json:"partitions"`
}

type MBRFilesystem struct {
	Number uint32 `json:"number"`
	Type   string `json:"type"`
	UUID   string `json:"uuid"`
}

func mbrRebuildScope(s inventory.Snapshot, req Request) (map[string]bool, error) {
	result := map[string]bool{}
	proof := req.MBRRebuild
	if proof == nil {
		return result, nil
	}
	invalid := func() (map[string]bool, error) {
		return nil, deny("MBR_REBUILD_SCOPE_INVALID", proof.DiskID, "必须重新核对同一普通MBR整盘及全部主分区")
	}
	if req.Action != "ordinary-editor-layout" && req.Action != "ordinary-editor-ready" && req.Action != "ordinary-ext4" || len(proof.Partitions) > 4 || len(proof.Digest) != 64 {
		return invalid()
	}
	if _, err := hex.DecodeString(proof.Digest); err != nil {
		return invalid()
	}
	disk, ok := s.Resource(proof.DiskID)
	if !ok || disk.Kind != "disk" || disk.Details["blockType"] == "loop" || disk.Filesystem != "" || disk.Protected || disk.ReadOnly || disk.Owner == "incus" || disk.Owner == "foreign" || disk.PartitionTable != "dos" && disk.PartitionTable != "mbr" && disk.PartitionTable != "msdos" {
		return invalid()
	}
	count := 0
	numbers := map[string]bool{}
	for _, part := range s.Resources {
		if len(part.Parents) != 1 || part.Parents[0] != disk.ID || part.Kind == "unallocated-range" {
			continue
		}
		claim, ok := proof.Partitions[part.ID]
		number := part.Details["partitionNumber"]
		if !ok || part.Kind != "partition" || number != "1" && number != "2" && number != "3" && number != "4" || numbers[number] || strconv.FormatUint(uint64(claim.Number), 10) != number || !part.Identity.Reliable || part.Identity.UUID == "" || part.Filesystem != claim.Type || claim.Type != "ext4" && claim.Type != "vfat" && claim.Type != "ntfs" && claim.Type != "exfat" || claim.UUID == "" || claim.UUID != part.Details["filesystemUUID"] {
			return invalid()
		}
		numbers[number] = true
		filesystems := 0
		for _, fs := range s.Resources {
			if len(fs.Parents) == 1 && fs.Parents[0] == part.ID {
				if fs.Kind != "filesystem" || fs.Filesystem != claim.Type || !fs.Identity.Reliable || fs.Identity.UUID != claim.UUID || fs.CurrentPath != part.CurrentPath {
					return invalid()
				}
				filesystems++
			}
			if fs.Kind == "filesystem" && strings.EqualFold(fs.Identity.UUID, claim.UUID) && (len(fs.Parents) != 1 || fs.Parents[0] != part.ID) {
				return invalid()
			}
		}
		if filesystems != 1 {
			return invalid()
		}
		result[part.ID] = true
		count++
	}
	if count != len(proof.Partitions) {
		return invalid()
	}
	for _, target := range req.Targets {
		if target.ID != disk.ID && !result[target.ID] || target.Mode != "erase" && target.Mode != "unmount" || req.Action == "ordinary-ext4" && target.Mode != "unmount" {
			return invalid()
		}
	}
	return result, nil
}
