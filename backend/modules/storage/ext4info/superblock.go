// Package ext4info reads filesystem geometry without mounting or modifying it.
// It reports superblock facts, not a filesystem integrity/health guarantee.
package ext4info

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
	"strings"
)

type Info struct {
	UUID                 string
	Bytes, BlockBytes    uint64
	State                uint16
	Checksum             bool
	JournalNeedsRecovery bool
	InternalJournal      bool
	OfflineResizeReady   bool
}

// Layout: https://docs.kernel.org/filesystems/ext4/super.html. A metadata-csum
// superblock uses the raw CRC32C accumulator (without the final complement).
func Read(reader io.ReaderAt, deviceBytes uint64, expectedUUID string) (Info, error) {
	var info Info
	raw := make([]byte, 1024)
	if _, err := reader.ReadAt(raw, 1024); err != nil {
		return info, err
	}
	u32 := func(offset int) uint32 { return binary.LittleEndian.Uint32(raw[offset : offset+4]) }
	if binary.LittleEndian.Uint16(raw[0x38:0x3a]) != 0xef53 || u32(0x4c) > 1 || u32(0x18) > 6 {
		return info, errors.New("EXT4_SUPERBLOCK_UNVERIFIED")
	}
	if u32(0x64)&0x400 != 0 {
		if raw[0x175] != 1 || ^crc32.Checksum(raw[:0x3fc], crc32.MakeTable(crc32.Castagnoli)) != u32(0x3fc) {
			return info, errors.New("EXT4_SUPERBLOCK_CHECKSUM_INVALID")
		}
		info.Checksum = true
	}
	blocks := uint64(u32(4))
	if u32(0x60)&0x80 != 0 {
		blocks |= uint64(u32(0x150)) << 32
	}
	info.BlockBytes = uint64(1024) << u32(0x18)
	if blocks == 0 || blocks > deviceBytes/info.BlockBytes {
		return info, errors.New("EXT4_SUPERBLOCK_SIZE_INVALID")
	}
	info.Bytes = blocks * info.BlockBytes
	uuid := hex.EncodeToString(raw[0x68:0x78])
	info.UUID = uuid[:8] + "-" + uuid[8:12] + "-" + uuid[12:16] + "-" + uuid[16:20] + "-" + uuid[20:]
	if expectedUUID == "" || !strings.EqualFold(info.UUID, expectedUUID) {
		return info, errors.New("EXT4_SUPERBLOCK_UUID_CHANGED")
	}
	info.State = binary.LittleEndian.Uint16(raw[0x3a:0x3c])
	info.JournalNeedsRecovery = u32(0x60)&4 != 0
	info.InternalJournal = u32(0x5c)&4 != 0 && u32(0xe0) != 0 && u32(0xe4) == 0 && u32(0x60)&8 == 0
	free := uint64(u32(0x0c))
	if u32(0x60)&0x80 != 0 {
		free |= uint64(u32(0x158)) << 32
	}
	lastCheck := uint64(u32(0x40)) | uint64(raw[0x277])<<32
	lastMount := uint64(u32(0x2c)) | uint64(raw[0x275])<<32
	info.OfflineResizeReady = info.State&1 != 0 && info.State&2 == 0 && lastCheck >= lastMount && free <= blocks && u32(0x10) <= u32(0) && u32(0xe8) == 0 && u32(0x60)&4 == 0
	return info, nil
}
