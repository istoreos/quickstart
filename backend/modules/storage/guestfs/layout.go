// Package guestfs exposes only a verified EXT4 filesystem in a private copy of
// an owner-exported single VM disk. It never opens an instance LV.
package guestfs

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"sort"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
)

const Policy = "single-disk-ext4-v1"

type Layout struct {
	Table      string `json:"table"`
	Offset     uint64 `json:"offset,string"`
	Length     uint64 `json:"length,string"`
	UUID       string `json:"uuid"`
	Filesystem string `json:"filesystem"`
}

func unsupported(detail string) error {
	return fmt.Errorf("GUEST_LAYOUT_UNSUPPORTED: %s；首轮仅支持单盘、单个 EXT4 数据文件系统", detail)
}
func invalid() error {
	return errors.New("GUEST_LAYOUT_INVALID: 来宾磁盘结构损坏或尚未核实，不能读取目录")
}

type extent struct {
	start, length uint64
	auxiliary     string
}

// Inspect accepts whole-disk EXT4, MBR primary partitions, or CRC-verified GPT.
// EFI/BIOS/swap are auxiliary, not application directories. Multiple data
// filesystems, extended partitions, LVM, encryption and unknown types fail closed.
func Inspect(reader io.ReaderAt, size uint64) (Layout, error) {
	var result Layout
	if size < 4096 || size%512 != 0 || size > uint64(^uint64(0)>>1) {
		return result, invalid()
	}
	if fs, err := filesystem(reader, size); err == nil {
		header := make([]byte, 1024)
		if _, e := reader.ReadAt(header, 0); e != nil {
			return result, e
		}
		if string(header[512:520]) == "EFI PART" || header[510] == 0x55 && header[511] == 0xaa && !bytes.Equal(header[446:510], make([]byte, 64)) {
			return result, unsupported("整盘 EXT4 与分区表签名冲突")
		}
		return Layout{Table: "none", Length: size, UUID: fs.UUID, Filesystem: "ext4"}, nil
	} else if !errors.Is(err, errNoFilesystem) {
		return result, err
	}
	first := make([]byte, 512)
	if _, err := reader.ReadAt(first, 0); err != nil {
		return result, err
	}
	if first[510] != 0x55 || first[511] != 0xaa {
		return result, errors.New("GUEST_FILESYSTEM_UNKNOWN: 未识别来宾分区表或文件系统，保留原恢复点并停止目录读取")
	}
	parts := []extent{}
	table := "mbr"
	protective := 0
	for i := 0; i < 4; i++ {
		p := first[446+i*16 : 462+i*16]
		if p[4] == 0 {
			if !bytes.Equal(p, make([]byte, 16)) {
				return result, invalid()
			}
			continue
		}
		if p[0] != 0 && p[0] != 128 {
			return result, invalid()
		}
		start, length := uint64(binary.LittleEndian.Uint32(p[8:12])), uint64(binary.LittleEndian.Uint32(p[12:16]))
		if start == 0 || length == 0 || start >= size/512 || length > size/512-start {
			return result, invalid()
		}
		if p[4] == 0xee {
			protective++
			continue
		}
		if p[4] != 0x83 && p[4] != 0x82 && p[4] != 0xef {
			return result, unsupported(fmt.Sprintf("MBR 分区类型 0x%02x", p[4]))
		}
		aux := ""
		if p[4] == 0x82 {
			aux = "swap"
		}
		if p[4] == 0xef {
			aux = "efi"
		}
		parts = append(parts, extent{start * 512, length * 512, aux})
	}
	if protective > 0 {
		if protective != 1 || len(parts) != 0 {
			return result, unsupported("混合 MBR/GPT")
		}
		var err error
		parts, err = gpt(reader, size)
		if err != nil {
			return result, err
		}
		table = "gpt"
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].start < parts[j].start })
	data := []extent{}
	for i, p := range parts {
		if i > 0 && parts[i-1].start+parts[i-1].length > p.start {
			return result, invalid()
		}
		if p.auxiliary == "" {
			data = append(data, p)
		} else if err := verifyAuxiliary(reader, p); err != nil {
			return result, err
		}
	}
	if len(data) != 1 {
		return result, unsupported("数据分区数量不是 1")
	}
	p := data[0]
	fs, err := filesystem(io.NewSectionReader(reader, int64(p.start), int64(p.length)), p.length)
	if errors.Is(err, errNoFilesystem) {
		return result, errors.New("GUEST_FILESYSTEM_UNKNOWN: 尚未核实数据分区内的文件系统，不能按 EXT4 读取")
	}
	if err != nil {
		return result, err
	}
	return Layout{Table: table, Offset: p.start, Length: p.length, UUID: fs.UUID, Filesystem: "ext4"}, nil
}

var errNoFilesystem = errors.New("filesystem signature absent")

func filesystem(reader io.ReaderAt, size uint64) (ext4info.Info, error) {
	var result ext4info.Info
	raw := make([]byte, 2048)
	if size < 2048 {
		return result, invalid()
	}
	if _, err := reader.ReadAt(raw, 0); err != nil {
		return result, err
	}
	for _, entry := range []struct {
		offset      int
		magic, kind string
	}{{0, "LUKS\xba\xbe", "LUKS 加密"}, {3, "-FVE-FS-", "BitLocker 加密"}, {3, "NTFS    ", "NTFS"}, {3, "EXFAT   ", "exFAT"}, {3, "ReFS\x00\x00\x00\x00", "ReFS"}, {0, "XFSB", "XFS"}, {512, "LABELONE", "来宾 LVM"}} {
		if bytes.Equal(raw[entry.offset:entry.offset+len(entry.magic)], []byte(entry.magic)) {
			return result, unsupported(entry.kind)
		}
	}
	if size >= 65536+72 {
		magic := make([]byte, 8)
		if _, err := reader.ReadAt(magic, 65536+64); err != nil {
			return result, err
		}
		if string(magic) == "_BHRfS_M" {
			return result, unsupported("Btrfs")
		}
	}
	sb := raw[1024:]
	if binary.LittleEndian.Uint16(sb[0x38:0x3a]) != 0xef53 {
		return result, errNoFilesystem
	}
	flags := binary.LittleEndian.Uint32(sb[0x60:0x64])
	if bytes.Equal(sb[0x68:0x78], make([]byte, 16)) {
		return result, invalid()
	}
	if !bytes.Equal(sb[0xd0:0xe0], make([]byte, 16)) {
		return result, unsupported("外部 EXT4 journal")
	}
	// Require extents (EXT4), no recovery-needed, external journal, inline or
	// encrypted data. A read-only noload mount must not hide uncommitted writes.
	if flags&0x40 == 0 {
		return result, unsupported("EXT2/EXT3")
	}
	if flags&(8|0x8000|0x10000) != 0 {
		return result, unsupported("EXT4 外部日志、inline data 或加密特性")
	}
	if flags&4 != 0 || binary.LittleEndian.Uint16(sb[0x3a:0x3c]) != 1 || binary.LittleEndian.Uint32(sb[0xe8:0xec]) != 0 {
		return result, errors.New("GUEST_EXT4_NOT_CLEAN: EXT4 需要日志恢复或完整性核对；请从所属模块正常关闭并核对文件系统后重新创建恢复点")
	}
	u := hex.EncodeToString(sb[0x68:0x78])
	uuid := u[:8] + "-" + u[8:12] + "-" + u[12:16] + "-" + u[16:20] + "-" + u[20:]
	result, err := ext4info.Read(reader, size, uuid)
	if err != nil {
		return result, fmt.Errorf("GUEST_EXT4_INVALID: %w", err)
	}
	return result, nil
}

func gpt(reader io.ReaderAt, size uint64) ([]extent, error) {
	readHeader := func(at uint64) ([]byte, error) {
		h := make([]byte, 512)
		if _, err := reader.ReadAt(h, int64(at*512)); err != nil {
			return nil, err
		}
		length := binary.LittleEndian.Uint32(h[12:16])
		if string(h[:8]) != "EFI PART" || binary.LittleEndian.Uint32(h[8:12]) != 0x10000 || length < 92 || length > 512 || binary.LittleEndian.Uint64(h[24:32]) != at {
			return nil, invalid()
		}
		checksum := binary.LittleEndian.Uint32(h[16:20])
		copy(h[16:20], []byte{0, 0, 0, 0})
		if crc32.ChecksumIEEE(h[:length]) != checksum {
			return nil, invalid()
		}
		return h, nil
	}
	h, err := readHeader(1)
	if err != nil {
		return nil, err
	}
	last := size/512 - 1
	if binary.LittleEndian.Uint64(h[32:40]) != last {
		return nil, invalid()
	}
	backup, err := readHeader(last)
	if err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint64(backup[32:40]) != 1 || !bytes.Equal(h[40:72], backup[40:72]) || !bytes.Equal(h[80:92], backup[80:92]) {
		return nil, invalid()
	}
	count, entrySize := binary.LittleEndian.Uint32(h[80:84]), binary.LittleEndian.Uint32(h[84:88])
	if count == 0 || count > 128 || entrySize != 128 {
		return nil, unsupported("GPT 条目数量或格式")
	}
	entriesLBA, backupLBA := binary.LittleEndian.Uint64(h[72:80]), binary.LittleEndian.Uint64(backup[72:80])
	sectors := (uint64(count)*128 + 511) / 512
	firstUsable, lastUsable := binary.LittleEndian.Uint64(h[40:48]), binary.LittleEndian.Uint64(h[48:56])
	if entriesLBA < 2 || entriesLBA >= last || sectors > last-entriesLBA || firstUsable < entriesLBA+sectors || lastUsable < firstUsable || backupLBA <= lastUsable || backupLBA >= last || sectors > last-backupLBA {
		return nil, invalid()
	}
	entries := make([]byte, int(count)*128)
	other := make([]byte, len(entries))
	if _, err = reader.ReadAt(entries, int64(entriesLBA*512)); err != nil {
		return nil, err
	}
	if _, err = reader.ReadAt(other, int64(backupLBA*512)); err != nil {
		return nil, err
	}
	if !bytes.Equal(entries, other) || crc32.ChecksumIEEE(entries) != binary.LittleEndian.Uint32(h[88:92]) {
		return nil, invalid()
	}
	parts := []extent{}
	for i := 0; i < int(count); i++ {
		p := entries[i*128 : (i+1)*128]
		if bytes.Equal(p[:16], make([]byte, 16)) {
			continue
		}
		start, end := binary.LittleEndian.Uint64(p[32:40]), binary.LittleEndian.Uint64(p[40:48])
		if start < firstUsable || end > lastUsable || end < start {
			return nil, invalid()
		}
		t := hex.EncodeToString(p[:16])
		aux := ""
		switch t {
		case "af3dc60f838472478e793d69d8477de4":
		case "28732ac11ff8d211ba4b00a0c93ec93b":
			aux = "efi"
		case "6dfd5706aba4c44384e50933c84b4f4f":
			aux = "swap"
		case "4861682149646f6e744e656564454649":
			return nil, unsupported("BIOS 引导分区内容尚未验证")
		default:
			return nil, unsupported("GPT 数据分区类型 " + t)
		}
		parts = append(parts, extent{start * 512, (end - start + 1) * 512, aux})
	}
	return parts, nil
}

func verifyAuxiliary(reader io.ReaderAt, p extent) error {
	r := io.NewSectionReader(reader, int64(p.start), int64(p.length))
	if _, err := filesystem(r, p.length); err == nil {
		return unsupported("辅助分区实际包含额外 EXT4 数据文件系统")
	} else if !errors.Is(err, errNoFilesystem) {
		return err
	}
	b := make([]byte, 4096)
	if p.length < 4096 {
		return invalid()
	}
	if _, err := r.ReadAt(b, 0); err != nil {
		return err
	}
	if p.auxiliary == "swap" {
		if string(b[4086:4096]) == "SWAPSPACE2" && binary.LittleEndian.Uint32(b[1024:1028]) == 1 && binary.LittleEndian.Uint32(b[1028:1032]) > 0 && uint64(binary.LittleEndian.Uint32(b[1028:1032])) < p.length/4096 {
			return nil
		}
		return unsupported("swap 分区内容或页大小尚未验证")
	}
	if p.auxiliary == "efi" {
		sector := binary.LittleEndian.Uint16(b[11:13])
		cluster := uint64(b[13])
		reserved := uint64(binary.LittleEndian.Uint16(b[14:16]))
		fats := uint64(b[16])
		total := uint64(binary.LittleEndian.Uint16(b[19:21]))
		if total == 0 {
			total = uint64(binary.LittleEndian.Uint32(b[32:36]))
		}
		fatSize := uint64(binary.LittleEndian.Uint16(b[22:24]))
		fat16 := string(b[54:62]) == "FAT16   "
		if !fat16 {
			fatSize = uint64(binary.LittleEndian.Uint32(b[36:40]))
		}
		overhead := reserved + fats*fatSize + (uint64(binary.LittleEndian.Uint16(b[17:19]))*32+511)/512
		if b[510] != 0x55 || b[511] != 0xaa || sector != 512 || cluster == 0 || cluster > 128 || cluster&(cluster-1) != 0 || reserved == 0 || fats < 1 || fats > 2 || fatSize == 0 || total <= overhead || total > p.length/512 {
			return unsupported("EFI 分区不是已核实的 FAT16/FAT32")
		}
		clusters := (total - overhead) / cluster
		if fat16 && clusters >= 4085 && clusters < 65525 && fatSize*512/2 >= clusters+2 {
			return nil
		}
		if !fat16 && string(b[82:90]) == "FAT32   " && clusters >= 65525 && clusters < 0x0ffffff5 && fatSize*512/4 >= clusters+2 && binary.LittleEndian.Uint32(b[44:48]) >= 2 && uint64(binary.LittleEndian.Uint32(b[44:48])) < clusters+2 {
			return nil
		}
		return unsupported("EFI 文件系统类型和容量结构未核实")
	}
	return unsupported("辅助分区内容未核实")
}
