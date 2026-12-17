package raidexec

import (
	"encoding/binary"
	"strconv"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestRaidPartitionUsesActualKernelRangeInsteadOfGuessedName(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		parent := inventory.Resource{ID: "parent"}
		table := ext4.GPT{Sector: sector, Last: 96*1024*1024/sector - 34, EntrySize: 128, Entries: make([]byte, 256)}
		copy(table.Entries, []byte{0x0f, 0x88, 0x9d, 0xa1, 0xfc, 0x05, 0x3b, 0x4d, 0xa0, 0x06, 0x74, 0x3f, 0x0f, 0x84, 0x91, 0x1e})
		table.Entries[16] = 1
		start := 16 * 1024 * 1024 / sector
		binary.LittleEndian.PutUint64(table.Entries[32:40], start)
		binary.LittleEndian.PutUint64(table.Entries[40:48], table.Last)
		part := inventory.Resource{ID: "kernel-part", CurrentPath: "/dev/unpredicted-node", Kind: "partition", Parents: []string{"parent"}, ReadState: inventory.Fresh, Identity: inventory.Identity{Reliable: true}, Extent: &inventory.Extent{StartSector: strconv.FormatUint(start, 10), LengthSectors: strconv.FormatUint(table.Last-start+1, 10), LogicalSectorBytes: strconv.FormatUint(sector, 10)}}
		size := strconv.FormatUint((table.Last-start+1)*sector, 10)
		part.Capacity.BlockBytes = &size
		part.Details = map[string]string{"kernelRangeState": "fresh", "kernelStart512": strconv.FormatUint(start*(sector/512), 10), "kernelLength512": strconv.FormatUint((table.Last-start+1)*(sector/512), 10)}
		snapshot := inventory.Snapshot{Resources: []inventory.Resource{part}}
		path, err := SelectPartition(snapshot, parent, table)
		if err != nil || path != part.CurrentPath {
			t.Fatal(path, err)
		}
		for _, change := range []string{"range", "extra", "wrong-type", "protected", "duplicate", "kernel-start", "kernel-size"} {
			changedPart := part
			changedTable := table
			changedTable.Entries = append([]byte{}, table.Entries...)
			changed := snapshot
			switch change {
			case "range":
				extent := *part.Extent
				extent.StartSector = "123"
				changedPart.Extent = &extent
			case "extra":
				changedTable.Entries[128] = 1
			case "wrong-type":
				changedTable.Entries[0] = 0
			case "protected":
				changedPart.Protected = true
			case "kernel-start":
				changedPart.Details = map[string]string{"kernelRangeState": "fresh", "kernelStart512": "1", "kernelLength512": part.Details["kernelLength512"]}
			case "kernel-size":
				wrong := "1"
				changedPart.Capacity.BlockBytes = &wrong
			case "duplicate":
				changed.Resources = append(changed.Resources, part)
			}
			if change != "duplicate" {
				changed.Resources = []inventory.Resource{changedPart}
			}
			if _, err = SelectPartition(changed, parent, changedTable); err == nil {
				t.Fatal("changed member accepted", sector, change)
			}
		}
	}
}

// The 512-byte case is the actual manual R3 readback: 1GiB disk,
// first usable tail sector 2097118, new member [32768,2095103].
func TestRaidPartitionAcceptsObservedOptimalEndOnly(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		last := uint64(1<<30)/sector - (2 + 16384/sector)
		alignedEnd := uint64((1<<30)-(1<<20))/sector - 1
		member := func(start, end uint64) (inventory.Snapshot, ext4.GPT) {
			table := ext4.GPT{Sector: sector, Last: last, EntrySize: 128, Entries: make([]byte, 256)}
			copy(table.Entries, []byte{0x0f, 0x88, 0x9d, 0xa1, 0xfc, 0x05, 0x3b, 0x4d, 0xa0, 0x06, 0x74, 0x3f, 0x0f, 0x84, 0x91, 0x1e})
			table.Entries[16] = 1
			binary.LittleEndian.PutUint64(table.Entries[32:40], start)
			binary.LittleEndian.PutUint64(table.Entries[40:48], end)
			size := strconv.FormatUint((end-start+1)*sector, 10)
			part := inventory.Resource{ID: "member", CurrentPath: "/dev/actual-kernel-member", Kind: "partition", Parents: []string{"parent"}, ReadState: inventory.Fresh, Identity: inventory.Identity{Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &size}, Extent: &inventory.Extent{StartSector: strconv.FormatUint(start, 10), LengthSectors: strconv.FormatUint(end-start+1, 10), LogicalSectorBytes: strconv.FormatUint(sector, 10)}, Details: map[string]string{"kernelRangeState": "fresh", "kernelStart512": strconv.FormatUint(start*(sector/512), 10), "kernelLength512": strconv.FormatUint((end-start+1)*(sector/512), 10)}}
			return inventory.Snapshot{Resources: []inventory.Resource{part}}, table
		}
		start := uint64(16<<20) / sector
		snapshot, table := member(start, alignedEnd)
		if got, err := SelectPartition(snapshot, inventory.Resource{ID: "parent"}, table); err != nil || got != "/dev/actual-kernel-member" {
			t.Fatalf("sector %d actual legacy optimal geometry rejected: %s %v", sector, got, err)
		}
		for _, end := range []uint64{alignedEnd - 1, alignedEnd + 1, alignedEnd - (1<<20)/sector, last + 1} {
			snapshot, table = member(start, end)
			if _, err := SelectPartition(snapshot, inventory.Resource{ID: "parent"}, table); err == nil {
				t.Fatalf("unreviewed end accepted: sector=%d end=%d", sector, end)
			}
		}
		snapshot, table = member(start-(1<<20)/sector, alignedEnd)
		if _, err := SelectPartition(snapshot, inventory.Resource{ID: "parent"}, table); err == nil {
			t.Fatal("changed 16MiB reservation accepted")
		}
	}
}
