package ext4

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

func checkGPTRepairKernel(s inventory.Snapshot, disk inventory.Resource, health GPTHealth) error {
	if health.State != "repairable-relocation" || disk.Kind != "disk" || disk.PartitionTable != "gpt" || disk.ReadState != inventory.Fresh || !disk.Identity.Reliable || disk.ReadOnly {
		return errors.New("GPT_REPAIR_SCOPE_INVALID")
	}
	if disk.Details["holdersState"] != "fresh" || disk.Details["maintenanceBusy"] != "" || disk.Details["recoveryFreezeState"] != "" || disk.Owner == "foreign" || disk.Owner == "incus" {
		return errors.New("GPT_REPAIR_SCOPE_INVALID")
	}
	for _, consumer := range disk.Consumers {
		if strings.HasPrefix(consumer.ID, "holder:") {
			return errors.New("GPT_REPAIR_SCOPE_INVALID")
		}
	}
	return checkGPTPartitionMap(s, disk, health)
}

func checkGPTPartitionMap(s inventory.Snapshot, disk inventory.Resource, health GPTHealth) error {
	if disk.Kind != "disk" || (health.State != "repairable-relocation" && health.State != "healthy") {
		return errors.New("GPT_REPAIR_KERNEL_MISMATCH")
	}
	_, sector, err := geometry(disk)
	if err != nil {
		return err
	}
	matched := map[uint32]bool{}
	for _, r := range s.Resources {
		if r.Kind != "partition" || len(r.Parents) != 1 || r.Parents[0] != disk.ID {
			continue
		}
		number, e := integer(r.Details["partitionNumber"])
		bounds, bErr := boundsFor(r, sector)
		if e != nil || bErr != nil || number == 0 || number > 128 || r.ReadState != inventory.Fresh || !r.Identity.Reliable {
			return errors.New("GPT_REPAIR_KERNEL_MISMATCH")
		}
		found := false
		for _, part := range health.Partitions {
			if part.Number == uint32(number) && part.Bounds == bounds && strings.EqualFold(part.UUID, r.Identity.UUID) {
				found = true
				break
			}
		}
		if !found || matched[uint32(number)] {
			return errors.New("GPT_REPAIR_KERNEL_MISMATCH")
		}
		matched[uint32(number)] = true
	}
	if len(matched) != len(health.Partitions) {
		return errors.New("GPT_REPAIR_KERNEL_MISMATCH")
	}
	return nil
}

// InspectGPTRepair reads only the selected raw disk. Inventory and the service
// independently compare its partition entries to the kernel's live nodes.
func (System) InspectGPTRepair(ctx context.Context, disk inventory.Resource) (GPTRepairScan, error) {
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return GPTRepairScan{Health: GPTHealth{State: "unknown", Reason: "GPT_READ_FAILED"}}, err
	}
	defer release()
	size, sector, err := geometry(disk)
	if err != nil {
		return GPTRepairScan{Health: GPTHealth{State: "unknown", Reason: "GPT_GEOMETRY_UNSUPPORTED"}}, err
	}
	file, err := os.Open(disk.CurrentPath)
	if err != nil {
		return GPTRepairScan{Health: GPTHealth{State: "unknown", Reason: "GPT_READ_FAILED"}}, err
	}
	defer file.Close()
	health, evidence := readGPTRepairAt(file, sector, size)
	scan := GPTRepairScan{Health: health}
	if evidence != nil {
		scan.Before = evidence.beforeImage()
	} else {
		scan.Before = readGPTDiagnosticSnapshot(file, sector, size)
	}
	return scan, nil
}

// Diagnostic snapshots are bounded raw metadata reads. A corrupt header is
// never trusted to choose an unbounded location or a repair source.
func readGPTDiagnosticSnapshot(file *os.File, sector, size uint64) GPTRepairBeforeImage {
	var result GPTRepairBeforeImage
	if sector != 512 && sector != 4096 || size%sector != 0 || size/sector < 128 {
		return result
	}
	total := size / sector
	read := func(lba, count uint64) []byte {
		if lba >= total || count == 0 || count > 4*1024*1024/sector || count > total-lba {
			return nil
		}
		data := make([]byte, count*sector)
		if _, err := file.ReadAt(data, int64(lba*sector)); err != nil {
			return nil
		}
		return data
	}
	entrySectors := uint64(16384) / sector
	result.MBR = read(0, 1)
	result.Primary = read(1, 1)
	result.Entries = read(2, entrySectors)
	result.TailHeader = read(total-1, 1)
	result.TailEntries = read(total-1-entrySectors, entrySectors)
	if len(result.Primary) != 0 {
		if h, err := parseHeader(result.Primary, sector, total); err == nil && h.alternate > entrySectors && h.alternate < total-1 && h.count == 128 && h.size == 128 {
			result.OldHeader = read(h.alternate, 1)
			result.OldEntries = read(h.alternate-entrySectors, entrySectors)
		}
	}
	return result
}

func (System) RepairGPT(ctx context.Context, expected inventory.Resource, digest string) error {
	return lease.Run(ctx, "迁移 GPT 备份并核对分区表", func() error {
		fd, err := unix.Open(expected.CurrentPath, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		file := os.NewFile(uintptr(fd), expected.CurrentPath)
		defer file.Close()
		var stat unix.Stat_t
		if err = unix.Fstat(fd, &stat); err != nil {
			return err
		}
		majorMinor := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
		if stat.Mode&unix.S_IFMT != unix.S_IFBLK || majorMinor != expected.Details["majorMinor"] {
			return errors.New("SOURCE_DEVICE_CHANGED")
		}
		var bytes uint64
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.BLKGETSIZE64), uintptr(unsafe.Pointer(&bytes)))
		if errno != 0 {
			return errno
		}
		sector, e := unix.IoctlGetInt(fd, unix.BLKSSZGET)
		wantedSize, wantedSector, gErr := geometry(expected)
		if e != nil || gErr != nil || sector <= 0 || uint64(sector) != wantedSector || bytes != wantedSize {
			return errors.New("SOURCE_GEOMETRY_CHANGED")
		}
		s := inventory.New(inventory.SystemHost{}).Snapshot(ctx, true)
		current, ok := s.Resource(expected.ID)
		if !ok || current.ReadState != inventory.Fresh || current.Identity != expected.Identity || current.Revision != expected.Revision || current.CurrentPath != expected.CurrentPath || current.Details["majorMinor"] != majorMinor || current.ReadOnly {
			return errors.New("SOURCE_CHANGED_AFTER_OPEN")
		}
		health, _ := readGPTRepairAt(file, wantedSector, wantedSize)
		if health.State != "repairable-relocation" || health.Digest != digest {
			return errors.New("GPT_REPAIR_SOURCE_CHANGED")
		}
		if err = checkGPTRepairKernel(s, current, health); err != nil {
			return err
		}
		// Inventory itself uses blockprobe.Read. Drain probes only after all
		// inventory and kernel checks; the writer rechecks raw bytes while Idle.
		release, err := blockprobe.Idle(ctx)
		if err != nil {
			return err
		}
		defer release()
		return writeGPTRelocation(file, digest, wantedSector, wantedSize)
	})
}

// Stable device names in the review are read from the verified path, not from
// user supplied confirmation text.
func gptRepairConfirmation(disk inventory.Resource) string {
	name := disk.CurrentPath
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToUpper(name)
}
