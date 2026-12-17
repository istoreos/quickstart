package guestfs

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"strings"
	"testing"
)

func ext4Fixture(size int) []byte {
	b := make([]byte, size)
	sb := b[1024:2048]
	binary.LittleEndian.PutUint16(sb[0x38:], 0xef53)
	binary.LittleEndian.PutUint16(sb[0x3a:], 1)
	binary.LittleEndian.PutUint32(sb[4:], uint32(size/1024))
	binary.LittleEndian.PutUint32(sb[0x4c:], 1)
	binary.LittleEndian.PutUint32(sb[0x60:], 0x40)
	copy(sb[0x68:0x78], []byte("guest-test-uuid01"))
	return b
}
func mbrFixture(kind byte) []byte {
	b := make([]byte, 4<<20)
	b[510], b[511] = 0x55, 0xaa
	p := b[446:462]
	p[4] = kind
	binary.LittleEndian.PutUint32(p[8:], 2048)
	binary.LittleEndian.PutUint32(p[12:], 4096)
	copy(b[1<<20:], ext4Fixture(2<<20))
	return b
}
func gptFixture() []byte {
	b := make([]byte, 4<<20)
	b[510], b[511] = 0x55, 0xaa
	b[450] = 0xee
	binary.LittleEndian.PutUint32(b[454:], 1)
	binary.LittleEndian.PutUint32(b[458:], uint32(len(b)/512-1))
	entries := make([]byte, 128*128)
	kind, _ := hex.DecodeString("af3dc60f838472478e793d69d8477de4")
	copy(entries[:16], kind)
	copy(entries[16:32], []byte("partition-uuid01"))
	binary.LittleEndian.PutUint64(entries[32:], 2048)
	binary.LittleEndian.PutUint64(entries[40:], 6143)
	last := uint64(len(b)/512 - 1)
	for _, v := range []struct{ at, other, table uint64 }{{1, last, 2}, {last, 1, last - 32}} {
		h := b[v.at*512 : (v.at+1)*512]
		copy(h, "EFI PART")
		binary.LittleEndian.PutUint32(h[8:], 0x10000)
		binary.LittleEndian.PutUint32(h[12:], 92)
		binary.LittleEndian.PutUint64(h[24:], v.at)
		binary.LittleEndian.PutUint64(h[32:], v.other)
		binary.LittleEndian.PutUint64(h[40:], 34)
		binary.LittleEndian.PutUint64(h[48:], last-33)
		copy(h[56:72], []byte("disk-uuid-000001"))
		binary.LittleEndian.PutUint64(h[72:], v.table)
		binary.LittleEndian.PutUint32(h[80:], 128)
		binary.LittleEndian.PutUint32(h[84:], 128)
		binary.LittleEndian.PutUint32(h[88:], crc32.ChecksumIEEE(entries))
		binary.LittleEndian.PutUint32(h[16:], crc32.ChecksumIEEE(h[:92]))
		copy(b[v.table*512:], entries)
	}
	copy(b[1<<20:], ext4Fixture(2<<20))
	return b
}

func TestInspectSingleEXT4WholeDiskMBRAndGPT(t *testing.T) {
	for _, v := range []struct {
		table  string
		data   []byte
		offset uint64
	}{{"none", ext4Fixture(2 << 20), 0}, {"mbr", mbrFixture(0x83), 1 << 20}, {"gpt", gptFixture(), 1 << 20}} {
		t.Run(v.table, func(t *testing.T) {
			layout, err := Inspect(bytes.NewReader(v.data), uint64(len(v.data)))
			if err != nil || layout.Table != v.table || layout.Offset != v.offset || layout.Length != 2<<20 || layout.Filesystem != "ext4" || layout.UUID == "" {
				t.Fatal(layout, err)
			}
		})
	}
}
func TestRejectUnsupportedDirtyAmbiguousAndCorruptLayouts(t *testing.T) {
	cases := map[string][]byte{}
	for _, kind := range []byte{0x07, 0x8e, 0xfd, 0x05} {
		cases["partition-"+hex.EncodeToString([]byte{kind})] = mbrFixture(kind)
	}
	b := ext4Fixture(2 << 20)
	binary.LittleEndian.PutUint32(b[1024+0x60:], 0x44)
	cases["needs-journal-replay"] = b
	b = ext4Fixture(2 << 20)
	binary.LittleEndian.PutUint32(b[1024+0x60:], 0x10040)
	cases["encrypted-ext4"] = b
	b = ext4Fixture(2 << 20)
	binary.LittleEndian.PutUint16(b[1024+0x3a:], 3)
	cases["fs-error"] = b
	b = ext4Fixture(2 << 20)
	clear(b[1024+0x68 : 1024+0x78])
	cases["uuid-absent"] = b
	b = mbrFixture(0x83)
	copy(b[462:478], b[446:462])
	cases["multiple-data-partitions"] = b
	b = mbrFixture(0x83)
	binary.LittleEndian.PutUint32(b[454:], 0xfffffff0)
	cases["partition-outside-image"] = b
	b = gptFixture()
	b[512+16] ^= 1
	cases["primary-header-crc"] = b
	b = gptFixture()
	b[len(b)-512+16] ^= 1
	cases["backup-header-crc"] = b
	b = gptFixture()
	b[1024+32] ^= 1
	cases["partition-array-crc"] = b
	b = gptFixture()
	b[466] = 0x83
	binary.LittleEndian.PutUint32(b[470:], 2048)
	binary.LittleEndian.PutUint32(b[474:], 1)
	cases["hybrid-table"] = b
	for _, magic := range []struct {
		offset int
		value  string
	}{{0, "LUKS\xba\xbe"}, {3, "-FVE-FS-"}, {3, "NTFS    "}, {0, "XFSB"}, {512, "LABELONE"}} {
		b = make([]byte, 2<<20)
		copy(b[magic.offset:], magic.value)
		cases[magic.value] = b
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Inspect(bytes.NewReader(data), uint64(len(data))); err == nil || !strings.HasPrefix(err.Error(), "GUEST_") {
				t.Fatal(err)
			}
		})
	}
}

func TestQCOWRejectsExternalAndEncryptedBeforeInvokingTools(t *testing.T) {
	base := make([]byte, 104)
	copy(base, "QFI\xfb")
	binary.BigEndian.PutUint32(base[4:], 3)
	binary.BigEndian.PutUint64(base[24:], 2<<20)
	if size, err := QCOWSize(bytes.NewReader(base), 4<<20); err != nil || size != 2<<20 {
		t.Fatal(size, err)
	}
	for _, offset := range []int{8, 16, 32, 72} {
		b := bytes.Clone(base)
		b[offset+3] = 1
		if _, err := QCOWSize(bytes.NewReader(b), 4<<20); err == nil {
			t.Fatalf("unsafe header accepted: %d", offset)
		}
	}
	if _, err := QCOWSize(bytes.NewReader(base), 1<<20); err == nil {
		t.Fatal("logical capacity ignored")
	}
}

func TestConflictingWholeEXT4AndPartitionTableIsNotSingleFilesystem(t *testing.T) {
	b := ext4Fixture(8 << 20)
	table := mbrFixture(0x83)
	copy(b[446:512], table[446:512])
	if layout, err := Inspect(bytes.NewReader(b), uint64(len(b))); err == nil {
		t.Fatal("ambiguous whole disk accepted", layout)
	}
}

func auxiliaryFixture(kind byte, body []byte) []byte {
	b := make([]byte, 32<<20)
	first := mbrFixture(0x83)
	copy(b, first)
	p := b[462:478]
	p[4] = kind
	binary.LittleEndian.PutUint32(p[8:], 8192)
	binary.LittleEndian.PutUint32(p[12:], 32768)
	copy(b[4<<20:], body)
	return b
}
func TestAuxiliaryPartitionLabelsCannotHideAdditionalDataFilesystems(t *testing.T) {
	for _, kind := range []byte{0x82, 0xef} {
		b := auxiliaryFixture(kind, ext4Fixture(16<<20))
		if layout, err := Inspect(bytes.NewReader(b), uint64(len(b))); err == nil {
			t.Fatal("mislabelled EXT4 accepted", kind, layout)
		}
		b = auxiliaryFixture(kind, make([]byte, 4096))
		if _, err := Inspect(bytes.NewReader(b), uint64(len(b))); err == nil {
			t.Fatal("unidentified auxiliary content accepted", kind)
		}
	}
}
func TestVerifiedSwapAndEFIMetadataAreExcludedFromTheOnlyDataFilesystem(t *testing.T) {
	fat := make([]byte, 4096)
	fat[510], fat[511] = 0x55, 0xaa
	binary.LittleEndian.PutUint16(fat[11:], 512)
	fat[13], fat[16] = 1, 2
	binary.LittleEndian.PutUint16(fat[14:], 1)
	binary.LittleEndian.PutUint16(fat[17:], 512)
	binary.LittleEndian.PutUint16(fat[19:], 32768)
	binary.LittleEndian.PutUint16(fat[22:], 128)
	copy(fat[54:], "FAT16   ")
	swap := make([]byte, 4096)
	copy(swap[4086:], "SWAPSPACE2")
	binary.LittleEndian.PutUint32(swap[1024:], 1)
	binary.LittleEndian.PutUint32(swap[1028:], 4095)
	for _, tc := range []struct {
		kind byte
		body []byte
	}{{0xef, fat}, {0x82, swap}} {
		b := auxiliaryFixture(tc.kind, tc.body)
		layout, err := Inspect(bytes.NewReader(b), uint64(len(b)))
		if err != nil || layout.Offset != 1<<20 || layout.Length != 2<<20 {
			t.Fatal(layout, err)
		}
	}
}
