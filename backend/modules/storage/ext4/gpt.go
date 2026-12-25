package ext4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

type GPT struct {
	DiskGUID      string `json:"diskGUID"`
	Sector        uint64 `json:"sector"`
	Total         uint64 `json:"total"`
	First         uint64 `json:"first"`
	Last          uint64 `json:"last"`
	EntryStart    uint64 `json:"entryStart"`
	BackupEntries uint64 `json:"backupEntries"`
	Count         uint32 `json:"count"`
	EntrySize     uint32 `json:"entrySize"`
	Entries       []byte `json:"-"`
	Digest        string `json:"digest"`
}
type gptHeader struct {
	current, alternate, first, last, entries uint64
	count, size, crc                         uint32
	guid                                     []byte
}

func parseHeader(raw []byte, sector, total uint64) (gptHeader, error) {
	var h gptHeader
	if len(raw) < 92 || string(raw[:8]) != "EFI PART" || binary.LittleEndian.Uint32(raw[8:12]) != 0x10000 || binary.LittleEndian.Uint32(raw[20:24]) != 0 {
		return h, errors.New("GPT_HEADER_INVALID")
	}
	n := binary.LittleEndian.Uint32(raw[12:16])
	if n < 92 || uint64(n) > sector {
		return h, errors.New("GPT_HEADER_SIZE_INVALID")
	}
	expected := binary.LittleEndian.Uint32(raw[16:20])
	copyRaw := append([]byte(nil), raw[:n]...)
	clear(copyRaw[16:20])
	if crc32.ChecksumIEEE(copyRaw) != expected {
		return h, errors.New("GPT_HEADER_CRC_INVALID")
	}
	h = gptHeader{binary.LittleEndian.Uint64(raw[24:32]), binary.LittleEndian.Uint64(raw[32:40]), binary.LittleEndian.Uint64(raw[40:48]), binary.LittleEndian.Uint64(raw[48:56]), binary.LittleEndian.Uint64(raw[72:80]), binary.LittleEndian.Uint32(raw[80:84]), binary.LittleEndian.Uint32(raw[84:88]), binary.LittleEndian.Uint32(raw[88:92]), append([]byte(nil), raw[56:72]...)}
	if h.current >= total || h.alternate >= total || h.first > h.last || h.last >= total || h.count == 0 || h.count > 4096 || h.size < 128 || h.size > 1024 || h.size%8 != 0 {
		return h, errors.New("GPT_GEOMETRY_INVALID")
	}
	return h, nil
}
func readGPT(reader io.ReaderAt, sector, totalBytes uint64) (GPT, error) {
	var table GPT
	if sector != 512 && sector != 4096 || totalBytes%sector != 0 || totalBytes/sector < 128 || totalBytes > uint64(^uint64(0)>>1) {
		return table, errors.New("GPT_GEOMETRY_UNSUPPORTED")
	}
	total := totalBytes / sector
	read := func(lba uint64, n uint64) ([]byte, error) {
		if lba >= total || n > 4*1024*1024 || n > totalBytes-lba*sector {
			return nil, errors.New("GPT_RANGE_INVALID")
		}
		raw := make([]byte, n)
		_, err := reader.ReadAt(raw, int64(lba*sector))
		return raw, err
	}
	mbr, err := read(0, sector)
	if err != nil {
		return table, err
	}
	if mbr[510] != 0x55 || mbr[511] != 0xaa {
		return table, errors.New("PROTECTIVE_MBR_INVALID")
	}
	protective := 0
	for i := 0; i < 4; i++ {
		kind := mbr[446+i*16+4]
		if kind == 0xee {
			protective++
		} else if kind != 0 {
			return table, errors.New("HYBRID_MBR_UNSUPPORTED")
		}
	}
	if protective != 1 {
		return table, errors.New("PROTECTIVE_MBR_INVALID")
	}
	raw, err := read(1, sector)
	if err != nil {
		return table, err
	}
	h, err := parseHeader(raw, sector, total)
	if err != nil {
		return table, err
	}
	backupRaw, err := read(total-1, sector)
	if err != nil {
		return table, err
	}
	b, err := parseHeader(backupRaw, sector, total)
	if err != nil {
		return table, err
	}
	entryBytes := uint64(h.count) * uint64(h.size)
	entrySectors := (entryBytes + sector - 1) / sector
	if h.current != 1 || h.alternate != total-1 || b.current != total-1 || b.alternate != 1 || h.entries < 2 || h.entries+entrySectors > h.first || b.entries <= h.last || b.entries+entrySectors > total-1 || h.first != b.first || h.last != b.last || h.count != b.count || h.size != b.size || h.crc != b.crc || !bytes.Equal(h.guid, b.guid) {
		return table, errors.New("GPT_PRIMARY_BACKUP_MISMATCH")
	}
	entries, err := read(h.entries, entryBytes)
	if err != nil {
		return table, err
	}
	backupEntries, err := read(b.entries, entryBytes)
	if err != nil {
		return table, err
	}
	if crc32.ChecksumIEEE(entries) != h.crc || !bytes.Equal(entries, backupEntries) {
		return table, errors.New("GPT_ENTRIES_CRC_INVALID")
	}
	table = GPT{Sector: sector, Total: total, First: h.first, Last: h.last, EntryStart: h.entries, BackupEntries: b.entries, Count: h.count, EntrySize: h.size, Entries: entries, DiskGUID: digest(h.guid), Digest: digest(struct{ Header, Entries []byte }{raw, entries})}
	occupied := []Bounds{}
	guids := map[string]bool{}
	for i := uint32(1); i <= table.Count; i++ {
		entry := table.entry(i)
		if emptyEntry(entry) {
			continue
		}
		guid := string(entry[16:32])
		if bytes.Equal(entry[16:32], make([]byte, 16)) || guids[guid] {
			return GPT{}, errors.New("GPT_PARTITION_IDENTITY_INVALID")
		}
		guids[guid] = true
		start := binary.LittleEndian.Uint64(entry[32:40])
		end := binary.LittleEndian.Uint64(entry[40:48])
		if start < h.first || end > h.last || end < start {
			return GPT{}, errors.New("GPT_PARTITION_BOUNDS_INVALID")
		}
		for _, prior := range occupied {
			if start <= prior.End && end >= prior.Start {
				return GPT{}, errors.New("GPT_PARTITIONS_OVERLAP")
			}
		}
		occupied = append(occupied, Bounds{Start: start, End: end})
	}
	return table, nil
}
func (t GPT) entry(number uint32) []byte {
	if number < 1 || number > t.Count {
		return nil
	}
	start := int(number-1) * int(t.EntrySize)
	return t.Entries[start : start+int(t.EntrySize)]
}
func emptyEntry(entry []byte) bool {
	return len(entry) < 16 || bytes.Equal(entry[:16], make([]byte, 16))
}
func (t GPT) nextNumber() (uint32, error) {
	for i := uint32(1); i <= t.Count; i++ {
		if emptyEntry(t.entry(i)) {
			return i, nil
		}
	}
	return 0, errors.New("GPT_TABLE_FULL")
}
func (t GPT) preserved(after GPT, changed uint32) error {
	if t.DiskGUID != after.DiskGUID || t.Sector != after.Sector || t.Total != after.Total || t.Count != after.Count || t.EntrySize != after.EntrySize {
		return errors.New("GPT_GEOMETRY_CHANGED")
	}
	for i := uint32(1); i <= t.Count; i++ {
		if i != changed && !bytes.Equal(t.entry(i), after.entry(i)) {
			return errors.New("PRESERVED_PARTITION_CHANGED")
		}
	}
	return nil
}
func (t GPT) bounds(number uint32) (Bounds, error) {
	entry := t.entry(number)
	if emptyEntry(entry) {
		return Bounds{}, errors.New("PARTITION_NOT_FOUND")
	}
	return Bounds{binary.LittleEndian.Uint64(entry[32:40]), binary.LittleEndian.Uint64(entry[40:48])}, nil
}
func ReadGPT(path string, sector, totalBytes uint64) (GPT, error) {
	file, err := os.Open(path)
	if err != nil {
		return GPT{}, err
	}
	defer file.Close()
	return readGPT(file, sector, totalBytes)
}

// ReadGPTFrom shares the validated primary/backup GPT parser with providers
// that already hold an approved block descriptor and must not reopen a path.
func ReadGPTFrom(reader io.ReaderAt, sector, totalBytes uint64) (GPT, error) {
	return readGPT(reader, sector, totalBytes)
}

// CheckPartition ties a different storage use case to the same validated raw
// entry, including its PARTUUID, rather than trusting only a kernel node size.
func (t GPT) CheckPartition(number uint32, start, length uint64, uuid string) error {
	entry := t.entry(number)
	if emptyEntry(entry) || length == 0 || start > ^uint64(0)-(length-1) {
		return errors.New("GPT_SELECTED_ENTRY_INVALID")
	}
	b, err := t.bounds(number)
	if err != nil {
		return err
	}
	actual := gptUUID(entry[16:32])
	if b.Start != start || b.End != start+length-1 || !strings.EqualFold(actual, uuid) {
		return errors.New("GPT_SELECTED_ENTRY_CHANGED")
	}
	return nil
}

func gptUUID(guid []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%02x%02x-%x", binary.LittleEndian.Uint32(guid[:4]), binary.LittleEndian.Uint16(guid[4:6]), binary.LittleEndian.Uint16(guid[6:8]), guid[8], guid[9], guid[10:16])
}

type PartitionInfo struct {
	Number   uint32 `json:"number"`
	Bounds   Bounds `json:"bounds"`
	UUID     string `json:"uuid"`
	TypeGUID string `json:"typeGUID"`
	Name     string `json:"name"`
}

// EntryBytes returns a copy so composition code can prove a type-only edit.
func (t GPT) EntryBytes(number uint32) []byte { return append([]byte(nil), t.entry(number)...) }

func (t GPT) Partitions() ([]PartitionInfo, error) {
	if t.Count == 0 || t.Count > 4096 || t.EntrySize < 128 || uint64(len(t.Entries)) != uint64(t.Count)*uint64(t.EntrySize) {
		return nil, errors.New("GPT_ENTRIES_INVALID")
	}
	parts := []PartitionInfo{}
	for n := uint32(1); n <= t.Count; n++ {
		e := t.entry(n)
		if emptyEntry(e) {
			continue
		}
		b, err := t.bounds(n)
		if err != nil {
			return nil, err
		}
		name := []uint16{}
		for i := 56; i < 128; i += 2 {
			v := binary.LittleEndian.Uint16(e[i : i+2])
			if v == 0 {
				break
			}
			name = append(name, v)
		}
		parts = append(parts, PartitionInfo{Number: n, Bounds: b, UUID: gptUUID(e[16:32]), TypeGUID: gptUUID(e[:16]), Name: string(utf16.Decode(name))})
	}
	return parts, nil
}

// Retained compares raw entries outside the finite slots approved by a fixed
// layout template. It never authorizes moving or shrinking retained partitions.
func (t GPT) Retained(after GPT, changed []uint32) error {
	if _, err := t.Partitions(); err != nil {
		return err
	}
	if _, err := after.Partitions(); err != nil {
		return err
	}
	if t.DiskGUID != after.DiskGUID || t.Sector != after.Sector || t.Total != after.Total || t.First != after.First || t.Last != after.Last || t.Count != after.Count || t.EntrySize != after.EntrySize || t.EntryStart != after.EntryStart || t.BackupEntries != after.BackupEntries {
		return errors.New("GPT_GEOMETRY_CHANGED")
	}
	allowed := map[uint32]bool{}
	for _, n := range changed {
		if n < 1 || n > t.Count || allowed[n] {
			return errors.New("GPT_CHANGE_SLOTS_INVALID")
		}
		allowed[n] = true
	}
	for n := uint32(1); n <= t.Count; n++ {
		if !allowed[n] && !bytes.Equal(t.entry(n), after.entry(n)) {
			return errors.New("PRESERVED_PARTITION_CHANGED")
		}
	}
	return nil
}
