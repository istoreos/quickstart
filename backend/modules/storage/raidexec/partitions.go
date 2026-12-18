package raidexec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"strconv"
)

// Match the actual kernel node to the one newly created GPT RAID entry. A
// guessed sda1/nvme0n1p1 name is never authority to write a member's contents.
func SelectPartition(snapshot inventory.Snapshot, parent inventory.Resource, table ext4.GPT) (string, error) {
	if table.EntrySize < 128 || len(table.Entries) < int(table.EntrySize) || (table.Sector != 512 && table.Sector != 4096) || len(table.Entries)%int(table.EntrySize) != 0 {
		return "", errors.New("RAID_GPT_INVALID")
	}
	entry := table.Entries[:table.EntrySize]
	raidType := []byte{0x0f, 0x88, 0x9d, 0xa1, 0xfc, 0x05, 0x3b, 0x4d, 0xa0, 0x06, 0x74, 0x3f, 0x0f, 0x84, 0x91, 0x1e}
	if !bytes.Equal(entry[:16], raidType) || bytes.Equal(entry[16:32], make([]byte, 16)) {
		return "", errors.New("RAID_PARTITION_TYPE_INVALID")
	}
	for offset := int(table.EntrySize); offset < len(table.Entries); offset += int(table.EntrySize) {
		if !bytes.Equal(table.Entries[offset:offset+16], make([]byte, 16)) {
			return "", errors.New("RAID_LAYOUT_CHANGED")
		}
	}
	start, end := binary.LittleEndian.Uint64(entry[32:40]), binary.LittleEndian.Uint64(entry[40:48])
	// This 16-MiB reservation is the inherited RAID member layout, not a rule
	// for ordinary EXT4 partitions or LVM. Replacement disks must fit this exact
	// member geometry; never silently move the start to reclaim the prefix.
	if start != 16*1024*1024/table.Sector || end < start || end > table.Last {
		return "", errors.New("RAID_RANGE_CHANGED")
	}
	// The existing "--align optimal ... 16MiB 100%" command can end at
	// the preceding MiB boundary (observed on native NVMe), leaving the GPT
	// backup tail free. Accept only that exact boundary or the last usable
	// sector, never an arbitrary shortened member or a changed reservation.
	grain := uint64(1024*1024) / table.Sector
	optimalEnd := table.Last - (table.Last%grain+1)%grain
	if end != table.Last && end != optimalEnd {
		return "", errors.New("RAID_RANGE_CHANGED")
	}
	path := ""
	for _, part := range snapshot.Resources {
		if part.Kind != "partition" || len(part.Parents) != 1 || part.Parents[0] != parent.ID {
			continue
		}
		if path != "" || part.ReadState != inventory.Fresh || !part.Identity.Reliable || part.Protected || part.ReadOnly || part.Extent == nil {
			return "", errors.New("RAID_MEMBER_NOT_READY")
		}
		if part.Extent.StartSector != strconv.FormatUint(start, 10) || part.Extent.LengthSectors != strconv.FormatUint(end-start+1, 10) || part.Extent.LogicalSectorBytes != strconv.FormatUint(table.Sector, 10) {
			return "", errors.New("RAID_KERNEL_RANGE_CHANGED")
		}
		kernelStart, startErr := strconv.ParseUint(part.Details["kernelStart512"], 10, 64)
		kernelLength, lengthErr := strconv.ParseUint(part.Details["kernelLength512"], 10, 64)
		if part.Details["kernelRangeState"] != "fresh" || startErr != nil || lengthErr != nil || kernelStart != start*(table.Sector/512) || kernelLength != (end-start+1)*(table.Sector/512) {
			return "", errors.New("RAID_KERNEL_RANGE_NOT_VERIFIED")
		}
		if part.Capacity.BlockBytes == nil || *part.Capacity.BlockBytes != strconv.FormatUint((end-start+1)*table.Sector, 10) {
			return "", errors.New("RAID_KERNEL_CAPACITY_CHANGED")
		}
		path = part.CurrentPath
	}
	return path, nil
}
