package ext4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

type interruptedGPTDevice struct {
	*os.File
	writes int
	stopAt int
}

func (d *interruptedGPTDevice) WriteAt(raw []byte, offset int64) (int, error) {
	d.writes++
	if d.writes == d.stopAt {
		return 0, errors.New("injected metadata write failure")
	}
	return d.File.WriteAt(raw, offset)
}

func relocationImage() sparseImage {
	const sector, oldSize, newSize = uint64(512), uint64(128 << 20), uint64(256 << 20)
	image := gptImage(sector, oldSize, map[uint32]Bounds{1: {2048, 8191}, 128: {34, 511}})
	binary.LittleEndian.PutUint32(image.segments[0][454:458], 1)
	binary.LittleEndian.PutUint32(image.segments[0][458:462], uint32(oldSize/sector-1))
	image.size = int64(newSize)
	stale := gptImage(sector, newSize, map[uint32]Bounds{1: {2048, 4095}})
	last := int64(newSize - sector)
	header := stale.segments[last]
	header[56] = 99
	binary.LittleEndian.PutUint32(header[16:20], 0)
	binary.LittleEndian.PutUint32(header[16:20], crc32.ChecksumIEEE(header[:92]))
	image.segments[last] = header
	image.segments[int64(newSize-33*sector)] = stale.segments[int64(newSize-33*sector)]
	return image
}

func TestGPTRepairRelocatesOnlyMetadataAndKeepsPartitions(t *testing.T) {
	const sector, size = uint64(512), uint64(256 << 20)
	image := relocationImage()
	file, err := os.OpenFile(filepath.Join(t.TempDir(), "disk.img"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(int64(size)); err != nil {
		t.Fatal(err)
	}
	for offset, raw := range image.segments {
		if _, err = file.WriteAt(raw, offset); err != nil {
			t.Fatal(err)
		}
	}
	health, evidence := readGPTRepairAt(file, sector, size)
	if evidence == nil {
		t.Fatalf("missing evidence: %+v", health)
	}
	before := append([]byte(nil), evidence.entries...)
	if err = writeGPTRelocation(file, health.Digest, sector, size); err != nil {
		t.Fatal(err)
	}
	table, err := readGPT(file, sector, size)
	if err != nil || table.Last != health.NewLast || !bytes.Equal(before, table.Entries) {
		t.Fatalf("repair readback: %v", err)
	}
	actual, _ := readGPTRepairAt(file, sector, size)
	if actual.State != "healthy" {
		t.Fatalf("health: %+v", actual)
	}
	old := make([]byte, sector)
	if _, err = file.ReadAt(old, int64(health.OldBackup*sector)); err != nil || bytes.Equal(old[:8], []byte("EFI PART")) {
		t.Fatalf("old backup header remains: %v", err)
	}
}

func TestGPTRepairClassifiesRelocatedBackupAndConflictingTail(t *testing.T) {
	const sector, size = uint64(512), uint64(256 << 20)
	image := relocationImage()
	if _, err := readGPT(image, sector, size); err == nil || err.Error() != "GPT_PRIMARY_BACKUP_MISMATCH" {
		t.Fatalf("strict parser: %v", err)
	}
	health, evidence := readGPTRepairAt(image, sector, size)
	if evidence == nil || health.State != "repairable-relocation" || !health.TailConflict || health.OldBackup != uint64(128<<20)/sector-1 || health.NewBackup != size/sector-1 || len(health.Partitions) != 2 {
		t.Fatalf("unexpected repair evidence: %+v", health)
	}
	image.segments[int64(128<<20)-33*int64(sector)][0] ^= 1
	health, _ = readGPTRepairAt(image, sector, size)
	if health.State != "ambiguous" {
		t.Fatalf("divergent old backup accepted: %+v", health)
	}
}

func TestGPTRepairInterruptedBeforePrimaryKeepsOldTableRepairable(t *testing.T) {
	const sector, size = uint64(512), uint64(256 << 20)
	for _, stopAt := range []int{1, 2, 3, 4} {
		t.Run(strconv.Itoa(stopAt), func(t *testing.T) {
			file, err := os.OpenFile(filepath.Join(t.TempDir(), "disk.img"), os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err = file.Truncate(int64(size)); err != nil {
				t.Fatal(err)
			}
			for offset, raw := range relocationImage().segments {
				if _, err = file.WriteAt(raw, offset); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := readGPTRepairAt(file, sector, size)
			device := &interruptedGPTDevice{File: file, stopAt: stopAt}
			if err = writeGPTRelocation(device, before.Digest, sector, size); err == nil {
				t.Fatal("injected failure did not stop writer")
			}
			after, evidence := readGPTRepairAt(file, sector, size)
			if after.State != "repairable-relocation" || evidence == nil || after.EntriesDigest != before.EntriesDigest {
				t.Fatalf("interrupted state: %+v", after)
			}
		})
	}
}

func TestGPTRepairDiagnosticSnapshotSurvivesAmbiguousOldEntries(t *testing.T) {
	const sector, size = uint64(512), uint64(256 << 20)
	file, err := os.OpenFile(filepath.Join(t.TempDir(), "disk.img"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(int64(size)); err != nil {
		t.Fatal(err)
	}
	image := relocationImage()
	image.segments[int64(128<<20)-33*int64(sector)][0] ^= 1
	for offset, raw := range image.segments {
		if _, err = file.WriteAt(raw, offset); err != nil {
			t.Fatal(err)
		}
	}
	health, evidence := readGPTRepairAt(file, sector, size)
	if health.State != "ambiguous" || evidence != nil {
		t.Fatalf("expected ambiguous: %+v", health)
	}
	backup := readGPTDiagnosticSnapshot(file, sector, size)
	if len(backup.MBR) != 512 || len(backup.Primary) != 512 || len(backup.OldHeader) != 512 || len(backup.OldEntries) != 16384 || len(backup.TailHeader) != 512 {
		t.Fatalf("incomplete diagnostic snapshot: %+v", backup)
	}
}
