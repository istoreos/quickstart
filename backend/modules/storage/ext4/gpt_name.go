package ext4

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"unicode/utf16"
)

// writeGPTName runs only through the existing pinned block writer and signed
// editor scope. OpenWrt's parted may silently lose non-ASCII names even with a
// UTF-8 locale. Encode GPT metadata directly; preserve all other entry bytes.
func writeGPTName(ctx context.Context, file *os.File, table GPT, number uint32, name string) error {
	value, err := partitionName(name)
	if err != nil {
		return err
	}
	if value == "" || number == 0 || number > table.Count || emptyEntry(table.entry(number)) {
		return errors.New("GPT_NAME_TARGET_INVALID")
	}
	entries := append([]byte(nil), table.Entries...)
	field := entries[(number-1)*table.EntrySize+56 : (number-1)*table.EntrySize+128]
	clear(field)
	for i, unit := range utf16.Encode([]rune(value)) {
		binary.LittleEndian.PutUint16(field[i*2:], unit)
	}
	entryCRC := crc32.ChecksumIEEE(entries)
	write := func(offset uint64, raw []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := file.WriteAt(raw, int64(offset))
		if err == nil && n != len(raw) {
			return io.ErrShortWrite
		}
		return err
	}
	// A failed or interrupted update remains an explicitly partial task. Never
	// repair a mismatching GPT automatically on retry.
	for _, pair := range [][2]uint64{{table.Total - 1, table.BackupEntries}, {1, table.EntryStart}} {
		header := make([]byte, table.Sector)
		if _, err := file.ReadAt(header, int64(pair[0]*table.Sector)); err != nil {
			return err
		}
		n := binary.LittleEndian.Uint32(header[12:16])
		if n < 92 || uint64(n) > table.Sector {
			return errors.New("GPT_HEADER_SIZE_INVALID")
		}
		binary.LittleEndian.PutUint32(header[88:92], entryCRC)
		clear(header[16:20])
		binary.LittleEndian.PutUint32(header[16:20], crc32.ChecksumIEEE(header[:n]))
		if err := write(pair[1]*table.Sector, entries); err != nil {
			return err
		}
		if err := write(pair[0]*table.Sector, header); err != nil {
			return err
		}
		if err := file.Sync(); err != nil {
			return err
		}
	}
	actual, err := readGPT(file, table.Sector, table.Total*table.Sector)
	if err != nil {
		return err
	}
	if err = table.Retained(actual, []uint32{number}); err != nil {
		return err
	}
	if string(actual.Entries) != string(entries) {
		return errors.New("GPT_NAME_READBACK_MISMATCH")
	}
	return nil
}
