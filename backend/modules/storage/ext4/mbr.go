package ext4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// MBR is read-only evidence for an explicitly destructive GPT rebuild. It is
// never an empty GPT and does not grant an execution or unmount capability.
type MBR struct {
	Sector     uint64         `json:"sector,string"`
	Total      uint64         `json:"total,string"`
	Signature  uint32         `json:"signature"`
	Digest     string         `json:"digest"`
	Partitions []MBRPartition `json:"partitions"`
}

type MBRPartition struct {
	Number uint32
	Type   byte
	Bounds Bounds
	// Native probes populate these from the same parent descriptor. Raw slot
	// parsing alone does not prove a filesystem, or make a blank slot EXT4.
	Filesystem string
	UUID       string
}

func (p MBRPartition) filesystemMatches(fs string) bool {
	switch p.Type {
	case 0x83:
		return fs == "ext4"
	case 0x07:
		return fs == "ntfs" || fs == "exfat"
	case 0x01, 0x04, 0x06, 0x0b, 0x0c, 0x0e:
		return fs == "vfat"
	}
	return false
}

func readMBR(reader io.ReaderAt, sector, size uint64) (MBR, error) {
	var result MBR
	if sector != 512 && sector != 4096 || size%sector != 0 || size/sector < 128 || size > uint64(^uint64(0)>>1) {
		return result, errors.New("MBR_GEOMETRY_UNSUPPORTED")
	}
	raw := make([]byte, sector)
	if _, err := reader.ReadAt(raw, 0); err != nil {
		return result, err
	}
	if raw[510] != 0x55 || raw[511] != 0xaa {
		return result, errors.New("MBR_SIGNATURE_INVALID")
	}
	// A boot program or active slot cannot be treated as ordinary data merely
	// because the current runtime did not boot from this disk.
	if !bytes.Equal(raw[:440], make([]byte, 440)) || raw[444] != 0 || raw[445] != 0 {
		return result, errors.New("MBR_BOOT_OR_UNKNOWN_METADATA: 引导或未核实结构仅查看")
	}
	result = MBR{Sector: sector, Total: size / sector, Signature: binary.LittleEndian.Uint32(raw[440:444]), Digest: digest(raw), Partitions: []MBRPartition{}}
	for i := 0; i < 4; i++ {
		slot := raw[446+16*i : 462+16*i]
		if slot[4] == 0 {
			if !bytes.Equal(slot, make([]byte, 16)) {
				return MBR{}, errors.New("MBR_SLOT_INVALID")
			}
			continue
		}
		if slot[0] != 0 {
			return MBR{}, errors.New("MBR_BOOT_OR_UNKNOWN_METADATA: 引导标记或未知标记仅查看")
		}
		part := MBRPartition{Number: uint32(i + 1), Type: slot[4]}
		if !part.filesystemMatches("ext4") && !part.filesystemMatches("vfat") && !part.filesystemMatches("ntfs") {
			return MBR{}, errors.New("MBR_STRUCTURE_UNSUPPORTED: 扩展、混合、系统或未知分区仅查看")
		}
		start, length := uint64(binary.LittleEndian.Uint32(slot[8:12])), uint64(binary.LittleEndian.Uint32(slot[12:16]))
		if start == 0 || length == 0 || start >= result.Total || length > result.Total-start || result.Signature == 0 {
			return MBR{}, errors.New("MBR_PARTITION_INVALID")
		}
		part.Bounds = Bounds{start, start + length - 1}
		for _, prior := range result.Partitions {
			if overlaps(part.Bounds, prior.Bounds) {
				return MBR{}, errors.New("MBR_PARTITIONS_OVERLAP")
			}
		}
		result.Partitions = append(result.Partitions, part)
	}
	// A DOS label reported by a tool does not disprove a surviving GPT header.
	// Inspect both native logical-sector locations and legacy 512-byte edges.
	for _, offset := range []uint64{sector, size - sector, 512, size - 512} {
		header := make([]byte, 8)
		if _, err := reader.ReadAt(header, int64(offset)); err != nil {
			return MBR{}, err
		}
		if string(header) == "EFI PART" {
			return MBR{}, errors.New("MBR_GPT_CONFLICT: 残留或混合GPT结构仅查看")
		}
	}
	return result, nil
}

// checkMBRRebuild joins raw slots to the complete current kernel/FS topology.
// The caller must read the raw evidence from the verified disk; this helper
// neither signs a plan nor performs any effect. Mounted data is allowed only
// for inspection before a separately confirmed actual-unmount operation.
func checkMBRRebuild(s inventory.Snapshot, disk inventory.Resource, table MBR, allowMounts bool) ([]inventory.Resource, error) {
	if disk.Kind != "disk" || disk.Details["blockType"] == "loop" || disk.PartitionTable != "dos" && disk.PartitionTable != "mbr" && disk.PartitionTable != "msdos" || disk.Filesystem != "" || disk.Protected || disk.ReadOnly {
		return nil, errors.New("MBR_REBUILD_SCOPE_INVALID")
	}
	size, sector, err := geometry(disk)
	if err != nil || sector != table.Sector || size/sector != table.Total || len(table.Digest) != 64 || len(table.Partitions) > 4 {
		return nil, errors.New("MBR_SOURCE_CHANGED")
	}
	if !sourceFresh(s, "ranges:"+disk.ID) {
		return nil, errors.New("RANGE_UNKNOWN")
	}
	// Eligibility is not erase authorization: the existing generic erase guard
	// deliberately rejects non-EXT4 signatures. Keep that boundary unchanged.
	if _, err = writeguard.Evaluate(s, writeguard.Request{Action: "ordinary-editor-ready", Targets: []writeguard.Target{{ID: disk.ID, Mode: "unmount"}}}, true); err != nil {
		return nil, err
	}
	resources := editorSubtree(s, disk.ID)
	parts := map[uint32]inventory.Resource{}
	for _, r := range resources {
		if r.Kind == "unallocated-range" {
			continue
		}
		if !allowMounts && len(r.Mounts) > 0 {
			return nil, errors.New("MBR_REBUILD_MOUNTED")
		}
		if r.Kind != "disk" && r.Kind != "partition" && r.Kind != "filesystem" || r.ReadState != inventory.Fresh || r.Protected || r.ReadOnly || r.Owner == "incus" || r.Owner == "foreign" {
			return nil, errors.New("MBR_REBUILD_PROTECTED")
		}
		if r.Kind == "filesystem" {
			if len(r.Parents) != 1 {
				return nil, errors.New("MBR_FILESYSTEM_UNKNOWN")
			}
			parent, ok := s.Resource(r.Parents[0])
			if !ok || parent.Kind != "partition" || len(parent.Parents) != 1 || parent.Parents[0] != disk.ID {
				return nil, errors.New("MBR_FILESYSTEM_UNKNOWN")
			}
			continue
		}
		if r.Details["holdersState"] != "fresh" {
			return nil, errors.New("OCCUPANCY_UNKNOWN")
		}
		for _, c := range r.Consumers {
			if strings.HasPrefix(c.ID, "holder:") || strings.HasPrefix(c.ID, "app:") {
				return nil, errors.New("MBR_REBUILD_IN_USE")
			}
		}
		if r.Kind == "disk" {
			continue
		}
		n, e := integer(r.Details["partitionNumber"])
		if e != nil || n < 1 || n > 4 || len(r.Parents) != 1 || r.Parents[0] != disk.ID {
			return nil, errors.New("MBR_KERNEL_LAYOUT_INCOMPLETE")
		}
		if _, exists := parts[uint32(n)]; exists {
			return nil, errors.New("MBR_KERNEL_LAYOUT_INCOMPLETE")
		}
		parts[uint32(n)] = r
	}
	if len(parts) != len(table.Partitions) {
		return nil, errors.New("MBR_KERNEL_LAYOUT_INCOMPLETE")
	}
	for _, part := range table.Partitions {
		r, ok := parts[part.Number]
		b, e := boundsFor(r, table.Sector)
		if !ok || e != nil || b != part.Bounds || !r.Identity.Reliable || !strings.EqualFold(r.Identity.UUID, fmt.Sprintf("%08x-%02x", table.Signature, part.Number)) || !part.filesystemMatches(r.Filesystem) {
			return nil, errors.New("MBR_KERNEL_LAYOUT_INCOMPLETE")
		}
		fs, ok := filesystem(s, r)
		if !ok || !fs.Identity.Reliable || !dataFilesystemUUID(fs.Filesystem, fs.Identity.UUID) || fs.CurrentPath != r.CurrentPath || fs.Filesystem != r.Filesystem || fs.Identity.UUID != r.Details["filesystemUUID"] || part.Filesystem != fs.Filesystem || !strings.EqualFold(part.UUID, fs.Identity.UUID) {
			return nil, errors.New("MBR_FILESYSTEM_UNKNOWN")
		}
		for _, other := range s.Resources {
			if other.Kind == "filesystem" && other.ID != fs.ID && (strings.EqualFold(other.Identity.UUID, fs.Identity.UUID) || len(other.Parents) == 1 && other.Parents[0] == r.ID) {
				return nil, errors.New("MBR_FILESYSTEM_AMBIGUOUS")
			}
		}
	}
	return resources, nil
}
