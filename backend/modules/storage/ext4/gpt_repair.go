package ext4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
)

// GPTHealth is a read-only assessment. Only relocatable copies may be used to
// construct a repair plan; the ordinary parser remains strict for all writes.
type GPTHealth struct {
	State         string          `json:"state"`
	Reason        string          `json:"reason,omitempty"`
	OldBackup     uint64          `json:"oldBackup,string,omitempty"`
	NewBackup     uint64          `json:"newBackup,string,omitempty"`
	NewLast       uint64          `json:"newLast,string,omitempty"`
	TailConflict  bool            `json:"tailConflict,omitempty"`
	Digest        string          `json:"digest,omitempty"`
	EntriesDigest string          `json:"entriesDigest,omitempty"`
	Partitions    []PartitionInfo `json:"partitions,omitempty"`
}

// The signed plan carries the exact preimage of every GPT metadata region that
// may be overwritten. It is also the downloadable recovery artifact.
type GPTRepairBeforeImage struct {
	MBR         []byte `json:"mbr"`
	Primary     []byte `json:"primary"`
	Entries     []byte `json:"entries"`
	OldEntries  []byte `json:"oldEntries"`
	OldHeader   []byte `json:"oldHeader"`
	TailEntries []byte `json:"tailEntries"`
	TailHeader  []byte `json:"tailHeader"`
}

type GPTRepairScan struct {
	Health GPTHealth            `json:"health"`
	Before GPTRepairBeforeImage `json:"before,omitempty"`
}

func (e *gptRepairEvidence) beforeImage() GPTRepairBeforeImage {
	return GPTRepairBeforeImage{e.mbr, e.primary, e.entries, e.oldEntries, e.oldHeader, e.tailEntries, e.tailHeader}
}

type gptRepairEvidence struct {
	health                                                                GPTHealth
	mbr, primary, entries, oldEntries, oldHeader, tailEntries, tailHeader []byte
	sector, total, entrySectors                                           uint64
}

func readGPTRepairAt(reader io.ReaderAt, sector, totalBytes uint64) (GPTHealth, *gptRepairEvidence) {
	health := GPTHealth{State: "unknown"}
	if sector != 512 && sector != 4096 || totalBytes%sector != 0 || totalBytes/sector < 128 || totalBytes > uint64(^uint64(0)>>1) {
		health.Reason = "GPT_GEOMETRY_UNSUPPORTED"
		return health, nil
	}
	if table, err := readGPT(reader, sector, totalBytes); err == nil {
		parts, partErr := table.Partitions()
		if partErr != nil {
			return GPTHealth{State: "invalid", Reason: partErr.Error()}, nil
		}
		return GPTHealth{State: "healthy", EntriesDigest: digest(table.Entries), Partitions: parts}, nil
	}
	total := totalBytes / sector
	read := func(lba, n uint64) ([]byte, error) {
		if lba >= total || n > 4*1024*1024 || n > totalBytes-lba*sector {
			return nil, errors.New("GPT_RANGE_INVALID")
		}
		data := make([]byte, n)
		_, err := reader.ReadAt(data, int64(lba*sector))
		return data, err
	}
	mbr, err := read(0, sector)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	if mbr[510] != 0x55 || mbr[511] != 0xaa {
		health.State = "invalid"
		health.Reason = "PROTECTIVE_MBR_INVALID"
		return health, nil
	}
	protective := 0
	for i := 0; i < 4; i++ {
		kind := mbr[446+i*16+4]
		if kind == 0xee {
			protective++
		} else if kind != 0 {
			health.State = "invalid"
			health.Reason = "HYBRID_MBR_UNSUPPORTED"
			return health, nil
		}
	}
	if protective != 1 {
		health.State = "invalid"
		health.Reason = "PROTECTIVE_MBR_INVALID"
		return health, nil
	}
	primary, err := read(1, sector)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	h, err := parseHeader(primary, sector, total)
	if err != nil {
		health.State = "invalid"
		health.Reason = err.Error()
		return health, nil
	}
	if h.current != 1 || h.alternate >= total-1 || h.count != 128 || h.size != 128 || h.entries != 2 {
		health.State = "invalid"
		health.Reason = "GPT_REPAIR_LAYOUT_UNSUPPORTED"
		return health, nil
	}
	entryBytes := uint64(h.count) * uint64(h.size)
	entrySectors := (entryBytes + sector - 1) / sector
	if h.alternate <= entrySectors || h.entries+entrySectors > h.first || h.last >= h.alternate-entrySectors || total-1 <= entrySectors || h.last >= total-1-entrySectors {
		health.State = "invalid"
		health.Reason = "GPT_REPAIR_GEOMETRY_INVALID"
		return health, nil
	}
	oldHeader, err := read(h.alternate, sector)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	b, err := parseHeader(oldHeader, sector, total)
	if err != nil {
		health.State = "invalid"
		health.Reason = err.Error()
		return health, nil
	}
	if b.current != h.alternate || b.alternate != 1 || b.entries != h.alternate-entrySectors || h.first != b.first || h.last != b.last || h.count != b.count || h.size != b.size || h.crc != b.crc || !bytes.Equal(h.guid, b.guid) {
		health.State = "ambiguous"
		health.Reason = "GPT_OLD_BACKUP_MISMATCH"
		return health, nil
	}
	entries, err := read(h.entries, entryBytes)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	oldEntries, err := read(b.entries, entryBytes)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	if crc32.ChecksumIEEE(entries) != h.crc || !bytes.Equal(entries, oldEntries) {
		health.State = "ambiguous"
		health.Reason = "GPT_OLD_ENTRIES_MISMATCH"
		return health, nil
	}
	table := GPT{Sector: sector, Total: total, First: h.first, Last: h.last, Count: h.count, EntrySize: h.size, Entries: entries}
	parts, err := table.Partitions()
	if err != nil {
		health.State = "invalid"
		health.Reason = err.Error()
		return health, nil
	}
	used := []Bounds{}
	ids := map[string]bool{}
	for _, part := range parts {
		if part.Bounds.Start < h.first || part.Bounds.End > h.last || part.Bounds.End < part.Bounds.Start || part.UUID == "00000000-0000-0000-0000-000000000000" || ids[part.UUID] {
			health.State = "invalid"
			health.Reason = "GPT_PARTITION_BOUNDS_INVALID"
			return health, nil
		}
		ids[part.UUID] = true
		for _, prior := range used {
			if part.Bounds.Start <= prior.End && part.Bounds.End >= prior.Start {
				health.State = "invalid"
				health.Reason = "GPT_PARTITIONS_OVERLAP"
				return health, nil
			}
		}
		used = append(used, part.Bounds)
	}
	tailHeader, err := read(total-1, sector)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	tailEntries, err := read(total-1-entrySectors, entrySectors*sector)
	if err != nil {
		health.Reason = "GPT_READ_FAILED"
		return health, nil
	}
	tailConflict := bytes.Equal(tailHeader[:8], []byte("EFI PART"))
	if tailConflict {
		if t, e := parseHeader(tailHeader, sector, total); e == nil && bytes.Equal(t.guid, h.guid) && t.crc != h.crc {
			health.State = "ambiguous"
			health.Reason = "GPT_TAIL_SAME_DISK_CONFLICT"
			return health, nil
		}
	}
	// The protective MBR may describe the old or full capacity. Its exact bytes
	// are committed to the plan and preserved outside the protective size field.
	if binary.LittleEndian.Uint32(mbr[446+8:446+12]) != 1 {
		health.State = "invalid"
		health.Reason = "PROTECTIVE_MBR_INVALID"
		return health, nil
	}
	health = GPTHealth{State: "repairable-relocation", OldBackup: h.alternate, NewBackup: total - 1, NewLast: total - 2 - entrySectors, TailConflict: tailConflict, EntriesDigest: digest(entries), Partitions: parts}
	evidence := &gptRepairEvidence{health: health, mbr: mbr, primary: primary, entries: entries, oldEntries: oldEntries, oldHeader: oldHeader, tailEntries: tailEntries, tailHeader: tailHeader, sector: sector, total: total, entrySectors: entrySectors}
	health.Digest = digest([]any{mbr, primary, entries, oldEntries, oldHeader, tailEntries, tailHeader})
	evidence.health = health
	return health, evidence
}
