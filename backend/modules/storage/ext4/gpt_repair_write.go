package ext4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math"
)

type gptRepairDevice interface {
	io.ReaderAt
	io.WriterAt
	Sync() error
}

// writeGPTRelocation only touches the PMBR and GPT metadata sectors committed
// by the evidence. The old backup header is cleared after strict readback.
func writeGPTRelocation(device gptRepairDevice, expected string, sector, totalBytes uint64) error {
	health, evidence := readGPTRepairAt(device, sector, totalBytes)
	if evidence == nil || health.State != "repairable-relocation" || health.Digest != expected {
		return errors.New("GPT_REPAIR_SOURCE_CHANGED")
	}
	write := func(lba uint64, raw []byte) error {
		if lba >= evidence.total || uint64(len(raw))%sector != 0 || lba > evidence.total-uint64(len(raw))/sector {
			return errors.New("GPT_REPAIR_WRITE_RANGE_INVALID")
		}
		n, err := device.WriteAt(raw, int64(lba*sector))
		if err != nil {
			return err
		}
		if n != len(raw) {
			return io.ErrShortWrite
		}
		return device.Sync()
	}
	newEntries := append([]byte(nil), evidence.entries...)
	newStart := evidence.total - 1 - evidence.entrySectors
	if err := write(newStart, newEntries); err != nil {
		return err
	}
	backup := append([]byte(nil), evidence.oldHeader...)
	binary.LittleEndian.PutUint64(backup[24:32], evidence.total-1)
	binary.LittleEndian.PutUint64(backup[32:40], 1)
	binary.LittleEndian.PutUint64(backup[48:56], health.NewLast)
	binary.LittleEndian.PutUint64(backup[72:80], newStart)
	setGPTHeaderCRC(backup)
	if err := write(evidence.total-1, backup); err != nil {
		return err
	}
	mbr := append([]byte(nil), evidence.mbr...)
	length := evidence.total - 1
	if length > math.MaxUint32 {
		length = math.MaxUint32
	}
	binary.LittleEndian.PutUint32(mbr[446+12:446+16], uint32(length))
	if err := write(0, mbr); err != nil {
		return err
	}
	primary := append([]byte(nil), evidence.primary...)
	binary.LittleEndian.PutUint64(primary[32:40], evidence.total-1)
	binary.LittleEndian.PutUint64(primary[48:56], health.NewLast)
	setGPTHeaderCRC(primary)
	if err := write(1, primary); err != nil {
		return err
	}
	table, err := readGPT(device, sector, totalBytes)
	if err != nil || !bytes.Equal(table.Entries, evidence.entries) || table.Last != health.NewLast || table.DiskGUID != digest(evidence.primary[56:72]) {
		return errors.New("GPT_REPAIR_READBACK_FAILED")
	}
	// A stale secondary header inside newly available space could be picked up
	// by later recovery tools. Clear its signature only after both new tables
	// have passed the strict parser.
	old := append([]byte(nil), evidence.oldHeader...)
	clear(old[:8])
	if err := write(health.OldBackup, old); err != nil {
		return err
	}
	table, err = readGPT(device, sector, totalBytes)
	if err != nil || !bytes.Equal(table.Entries, evidence.entries) {
		return errors.New("GPT_REPAIR_READBACK_FAILED")
	}
	return nil
}

func setGPTHeaderCRC(raw []byte) {
	clear(raw[16:20])
	size := binary.LittleEndian.Uint32(raw[12:16])
	binary.LittleEndian.PutUint32(raw[16:20], crc32.ChecksumIEEE(raw[:size]))
}
