package ext4info

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func superblock() []byte {
	b := make([]byte, 2048)
	s := b[1024:]
	binary.LittleEndian.PutUint16(s[0x38:], 0xef53)
	binary.LittleEndian.PutUint32(s[4:], 16384)
	binary.LittleEndian.PutUint32(s[0x18:], 2)
	binary.LittleEndian.PutUint32(s[0x4c:], 1)
	binary.LittleEndian.PutUint32(s[0x64:], 0x400)
	s[0x175] = 1
	copy(s[0x68:], []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	binary.LittleEndian.PutUint32(s[0x3fc:], ^crc32.Checksum(s[:0x3fc], crc32.MakeTable(crc32.Castagnoli)))
	return b
}

const uuid = "01020304-0506-0708-090a-0b0c0d0e0f10"

func TestSuperblockGeometryUUIDChecksumAndBounds(t *testing.T) {
	b := superblock()
	info, err := Read(bytes.NewReader(b), 128*1024*1024, uuid)
	if err != nil || info.Bytes != 64*1024*1024 || !info.Checksum {
		t.Fatal(info, err)
	}
	for _, spec := range []struct {
		data   []byte
		device uint64
		uuid   string
	}{{b, 32 * 1024 * 1024, uuid}, {b, 128 * 1024 * 1024, "other"}, {b[:1024], 128 * 1024 * 1024, uuid}} {
		if _, err := Read(bytes.NewReader(spec.data), spec.device, spec.uuid); err == nil {
			t.Fatal("accepted invalid facts")
		}
	}
	b[1024+4]++
	if _, err := Read(bytes.NewReader(b), 128*1024*1024, uuid); err == nil {
		t.Fatal("corrupt metadata accepted")
	}
}

func TestOfflineResizeReadinessFollowsNativeSafetyPrerequisites(t *testing.T) {
	for _, spec := range []struct {
		name   string
		change func([]byte)
		ready  bool
	}{
		{"checked after mount", func(s []byte) {}, true},
		{"mounted since check", func(s []byte) { binary.LittleEndian.PutUint32(s[0x2c:], 101) }, false},
		{"filesystem error", func(s []byte) { binary.LittleEndian.PutUint16(s[0x3a:], 3) }, false},
		{"journal recovery", func(s []byte) { binary.LittleEndian.PutUint32(s[0x60:], 4) }, false},
		{"orphan pending", func(s []byte) { binary.LittleEndian.PutUint32(s[0xe8:], 1) }, false},
	} {
		t.Run(spec.name, func(t *testing.T) {
			b := superblock()
			s := b[1024:]
			binary.LittleEndian.PutUint16(s[0x3a:], 1)
			binary.LittleEndian.PutUint32(s[0x40:], 100)
			binary.LittleEndian.PutUint32(s[0x2c:], 99)
			spec.change(s)
			binary.LittleEndian.PutUint32(s[0x3fc:], ^crc32.Checksum(s[:0x3fc], crc32.MakeTable(crc32.Castagnoli)))
			got, err := Read(bytes.NewReader(b), 128*1024*1024, uuid)
			if err != nil || got.OfflineResizeReady != spec.ready {
				t.Fatal(got, err)
			}
		})
	}
}

func TestInternalPendingJournalFactsRequireValidSuperblock(t *testing.T) {
	for _, mode := range []string{"internal-pending", "clean", "external", "bad-checksum"} {
		b := superblock()
		s := b[1024:]
		binary.LittleEndian.PutUint32(s[0x5c:], 4)
		binary.LittleEndian.PutUint32(s[0xe0:], 8)
		binary.LittleEndian.PutUint32(s[0x60:], 4)
		if mode == "clean" {
			binary.LittleEndian.PutUint32(s[0x60:], 0)
		}
		if mode == "external" {
			binary.LittleEndian.PutUint32(s[0xe4:], 123)
		}
		binary.LittleEndian.PutUint32(s[0x3fc:], ^crc32.Checksum(s[:0x3fc], crc32.MakeTable(crc32.Castagnoli)))
		if mode == "bad-checksum" {
			s[0x60] ^= 4
		}
		info, err := Read(bytes.NewReader(b), 128*1024*1024, uuid)
		if mode == "bad-checksum" {
			if err == nil {
				t.Fatal("corrupt journal flags accepted")
			}
			continue
		}
		if err != nil || info.InternalJournal != (mode != "external") || info.JournalNeedsRecovery != (mode != "clean") {
			t.Fatal(mode, info, err)
		}
	}
}
