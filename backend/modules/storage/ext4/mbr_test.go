package ext4

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func mbrImage(sector uint64, slots map[int]byte) sparseImage {
	raw := make([]byte, sector)
	raw[510], raw[511] = 0x55, 0xaa
	binary.LittleEndian.PutUint32(raw[440:444], 0x1234abcd)
	for n, kind := range slots {
		slot := raw[446+16*(n-1) : 462+16*(n-1)]
		slot[4] = kind
		binary.LittleEndian.PutUint32(slot[8:12], uint32(n*4096))
		binary.LittleEndian.PutUint32(slot[12:16], 2048)
	}
	return sparseImage{size: 128 * 1024 * 1024, segments: map[int64][]byte{0: raw}}
}

func TestMBRReadOnlyOrdinarySlotsAndGeometry(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		for _, slots := range []map[int]byte{{}, {1: 0x83}, {1: 0x83, 2: 0x0c, 3: 0x07, 4: 0x0e}, {4: 0x83}} {
			t.Run(fmt.Sprint(sector, slots), func(t *testing.T) {
				image := mbrImage(sector, slots)
				table, err := readMBR(image, sector, uint64(image.size))
				if err != nil || len(table.Partitions) != len(slots) || table.Sector != sector || table.Total != uint64(image.size)/sector || len(table.Digest) != 64 {
					t.Fatal(table, err)
				}
				for _, part := range table.Partitions {
					if part.Type != slots[int(part.Number)] || part.Bounds != (Bounds{uint64(part.Number) * 4096, uint64(part.Number)*4096 + 2047}) {
						t.Fatal(part)
					}
				}
				before := table.Digest
				image.segments[0][441]++
				after, err := readMBR(image, sector, uint64(image.size))
				if err != nil || before == after.Digest {
					t.Fatal("disk signature change was not bound", err)
				}
			})
		}
	}
}

func TestMBRRejectsBootExtendedHybridMalformedAndReadFailures(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		cases := map[string]func(*sparseImage){
			"missing-signature": func(i *sparseImage) { i.segments[0][510] = 0 },
			"bootstrap":         func(i *sparseImage) { i.segments[0][0] = 0xeb },
			"reserved":          func(i *sparseImage) { i.segments[0][444] = 1 },
			"active":            func(i *sparseImage) { i.segments[0][446] = 0x80 },
			"invalid-boot":      func(i *sparseImage) { i.segments[0][446] = 1 },
			"signature-zero":    func(i *sparseImage) { clear(i.segments[0][440:444]) },
			"dirty-empty-slot":  func(i *sparseImage) { i.segments[0][478] = 1 },
			"zero-start":        func(i *sparseImage) { clear(i.segments[0][454:458]) },
			"zero-length":       func(i *sparseImage) { clear(i.segments[0][458:462]) },
			"overflow-range":    func(i *sparseImage) { binary.LittleEndian.PutUint32(i.segments[0][458:462], ^uint32(0)) },
			"overlap":           func(i *sparseImage) { copy(i.segments[0][462:478], i.segments[0][446:462]) },
		}
		for _, kind := range []byte{0x05, 0x0f, 0x85, 0xee, 0xef, 0x82, 0x8e, 0xfd, 0xff} {
			cases[fmt.Sprintf("unsupported-%02x", kind)] = func(i *sparseImage) { i.segments[0][450] = kind }
		}
		for _, offset := range []uint64{sector, uint64(128*1024*1024) - sector, 512, 128*1024*1024 - 512} {
			cases[fmt.Sprint("gpt-at-", offset)] = func(i *sparseImage) {
				if offset < sector {
					copy(i.segments[0][offset:], "EFI PART")
				} else {
					i.segments[int64(offset)] = []byte("EFI PART")
				}
			}
		}
		for name, mutate := range cases {
			t.Run(fmt.Sprint(sector, "/", name), func(t *testing.T) {
				image := mbrImage(sector, map[int]byte{1: 0x83})
				mutate(&image)
				if _, err := readMBR(image, sector, uint64(image.size)); err == nil {
					t.Fatal("unsafe MBR accepted")
				}
			})
		}
	}
	for _, geometry := range [][2]uint64{{0, 0}, {1024, 128 * 1024 * 1024}, {512, 100}, {4096, 128*1024*1024 + 1}, {512, ^uint64(0)}} {
		if _, err := readMBR(mbrImage(512, nil), geometry[0], geometry[1]); err == nil {
			t.Fatal("bad geometry accepted", geometry)
		}
	}
	image := mbrImage(512, map[int]byte{1: 0x83})
	if _, err := readMBR(io.NewSectionReader(image, 0, 1024), 512, uint64(image.size)); err == nil {
		t.Fatal("unreadable backup edge accepted")
	}
}

func mbrSnapshot(t *testing.T) (inventory.Snapshot, MBR) {
	t.Helper()
	r, _ := mountedFixture()
	s := r.Snapshot(context.Background(), true)
	s.Resources[0].PartitionTable = "dos"
	s.Resources[1].Identity.UUID = "1234abcd-01"
	s.Resources[1].Details["partitionNumber"] = "1"
	s.Resources[1].Details["filesystemUUID"] = s.Resources[2].Identity.UUID
	image := mbrImage(512, map[int]byte{1: 0x83})
	binary.LittleEndian.PutUint32(image.segments[0][454:458], 2048)
	binary.LittleEndian.PutUint32(image.segments[0][458:462], 200000-2048+1)
	table, err := readMBR(image, 512, uint64(image.size))
	if err != nil {
		t.Fatal(err)
	}
	table.Partitions[0].Filesystem, table.Partitions[0].UUID = "ext4", s.Resources[2].Identity.UUID
	return s, table
}

func TestMBRReadOnlyAdmissionJoinsRawKernelAndFilesystemEvidence(t *testing.T) {
	for _, fs := range []string{"ext4", "vfat", "ntfs", "exfat"} {
		t.Run(fs, func(t *testing.T) {
			s, table := mbrSnapshot(t)
			kind := byte(0x83)
			if fs == "vfat" {
				kind = 0x0c
			} else if fs != "ext4" {
				kind = 0x07
			}
			table.Partitions[0].Type = kind
			table.Partitions[0].Filesystem = fs
			s.Resources[1].Filesystem, s.Resources[2].Filesystem = fs, fs
			if fs != "ext4" {
				uuid := "1234-ABCD"
				if fs == "ntfs" {
					uuid = "0123456789ABCDEF"
				}
				s.Resources[1].Details["filesystemUUID"], s.Resources[2].Identity.UUID, table.Partitions[0].UUID = uuid, uuid, uuid
			}
			if _, err := checkMBRRebuild(s, s.Resources[0], table, false); err != nil {
				t.Fatal(err)
			}
			if fs != "ext4" {
				_, err := writeguard.Evaluate(s, writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: "disk", Mode: "erase"}}}, true)
				if err == nil || !strings.Contains(err.Error(), "FOREIGN_SIGNATURE") {
					t.Fatal("read-only proof weakened the generic erase boundary", err)
				}
			}
			s.Resources[1].Mounts, s.Resources[2].Mounts = []string{"/mnt/data"}, []string{"/mnt/data"}
			if _, err := checkMBRRebuild(s, s.Resources[0], table, true); err != nil {
				t.Fatal("read-only mounted inspection rejected", err)
			}
			if _, err := checkMBRRebuild(s, s.Resources[0], table, false); err == nil {
				t.Fatal("mounted evidence granted planning")
			}
		})
	}
	for name, mutate := range map[string]func(*inventory.Snapshot){
		"root":                 func(s *inventory.Snapshot) { s.Resources[0].Protected = true },
		"loop":                 func(s *inventory.Snapshot) { s.Resources[0].Details["blockType"] = "loop" },
		"boot":                 func(s *inventory.Snapshot) { s.Resources[1].Protected = true },
		"whole-fs":             func(s *inventory.Snapshot) { s.Resources[0].Filesystem = "ext4" },
		"gpt":                  func(s *inventory.Snapshot) { s.Resources[0].PartitionTable = "gpt" },
		"unknown-table":        func(s *inventory.Snapshot) { s.Resources[0].PartitionTable = "" },
		"incus":                func(s *inventory.Snapshot) { s.Resources[1].Owner = "incus" },
		"foreign":              func(s *inventory.Snapshot) { s.Resources[1].Owner = "foreign" },
		"unknown-blocks":       func(s *inventory.Snapshot) { s.Sources[0].ReadState = "error" },
		"unknown-ranges":       func(s *inventory.Snapshot) { s.Sources[4].ReadState = "error" },
		"unknown-holder":       func(s *inventory.Snapshot) { s.Resources[1].Details["holdersState"] = "unknown" },
		"kernel-mismatch":      func(s *inventory.Snapshot) { s.Resources[1].Details["kernelStart512"] = "4096" },
		"partuuid-mismatch":    func(s *inventory.Snapshot) { s.Resources[1].Identity.UUID = "1234abcd-02" },
		"unknown-filesystem":   func(s *inventory.Snapshot) { s.Resources[1].Filesystem = "" },
		"wrong-filesystem":     func(s *inventory.Snapshot) { s.Resources[1].Filesystem = "vfat" },
		"fsuuid-mismatch":      func(s *inventory.Snapshot) { s.Resources[1].Details["filesystemUUID"] = "other" },
		"fs-path-mismatch":     func(s *inventory.Snapshot) { s.Resources[2].CurrentPath = "/dev/other" },
		"unreliable-partition": func(s *inventory.Snapshot) { s.Resources[1].Identity.Reliable = false },
		"duplicate-fs": func(s *inventory.Snapshot) {
			r := s.Resources[2]
			r.ID = "fs-other"
			s.Resources = append(s.Resources, r)
		},
		"two-fs-signatures": func(s *inventory.Snapshot) {
			r := s.Resources[2]
			r.ID = "fs-other"
			r.Identity.UUID = "another"
			s.Resources = append(s.Resources, r)
		},
		"whole-fs-child": func(s *inventory.Snapshot) { s.Resources[2].Parents = []string{"disk"} },
		"missing-fs":     func(s *inventory.Snapshot) { s.Resources = s.Resources[:2] },
		"missing-kernel": func(s *inventory.Snapshot) { s.Resources = s.Resources[:1] },
		"duplicate-number": func(s *inventory.Snapshot) {
			r := s.Resources[1]
			r.ID = "part-extra"
			s.Resources = append(s.Resources, r)
		},
		"logical":  func(s *inventory.Snapshot) { s.Resources[1].Details["partitionNumber"] = "5" },
		"app":      func(s *inventory.Snapshot) { s.Resources[1].Consumers = []inventory.Consumer{{ID: "app:docker"}} },
		"dm":       func(s *inventory.Snapshot) { s.Resources[1].Consumers = []inventory.Consumer{{ID: "holder:dm-0"}} },
		"readonly": func(s *inventory.Snapshot) { s.Resources[1].ReadOnly = true },
	} {
		t.Run(name, func(t *testing.T) {
			s, table := mbrSnapshot(t)
			mutate(&s)
			if _, err := checkMBRRebuild(s, s.Resources[0], table, true); err == nil {
				t.Fatal("unsafe evidence accepted")
			}
		})
	}
}

func TestMBRReadOnlyEmptyAnd4KSnapshotEvidence(t *testing.T) {
	r, _ := fixture()
	s := r.Snapshot(context.Background(), true)
	s.Resources[0].PartitionTable = "dos"
	image := mbrImage(512, nil)
	table, err := readMBR(image, 512, uint64(image.size))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = checkMBRRebuild(s, s.Resources[0], table, false); err != nil {
		t.Fatal(err)
	}
	s, table = mbrSnapshot(t)
	table.Sector = 4096
	table.Total /= 8
	table.Partitions[0].Bounds = Bounds{2048, 4095}
	s.Resources[0].Details["logicalSectorBytes"] = "4096"
	s.Resources[1].Extent = ptrExtent(extent(table.Partitions[0].Bounds, 4096))
	s.Resources[1].Details["kernelStart512"] = "16384"
	s.Resources[1].Details["kernelLength512"] = "16384"
	partBytes := "8388608"
	s.Resources[1].Capacity.BlockBytes = &partBytes
	if _, err = checkMBRRebuild(s, s.Resources[0], table, false); err != nil {
		t.Fatal("4K kernel units were confused with logical sectors", err)
	}
	s.Resources[1].Details["kernelStart512"] = "2048"
	if _, err = checkMBRRebuild(s, s.Resources[0], table, false); err == nil {
		t.Fatal("4K kernel mismatch accepted")
	}
}

func TestMBRReadOnlyProofDoesNotOpenExistingEditorWriteRoute(t *testing.T) {
	r, p, service, _ := editorFixture(t, false)
	r.s.Resources[0].PartitionTable = "dos"
	_, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk"}, true)
	if err == nil || !strings.Contains(err.Error(), "EDITOR_TABLE_UNSUPPORTED") || len(p.calls) != 0 {
		t.Fatal("MBR gate A exposed a writer", err, p.calls)
	}
}
