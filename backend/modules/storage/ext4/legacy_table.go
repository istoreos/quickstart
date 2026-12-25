package ext4

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

type legacyTableReader interface {
	LegacyTable(context.Context, inventory.Resource) (GPT, error)
}

// LegacyTable is the read-only evidence for converting an old whole-device
// EXT4 into a GPT with real partitions. It is intentionally separate from
// EmptyTable: an existing filesystem has a signature and may have nonzero
// data at both disk edges. The editor scope checks mounts, consumers, ownership
// and the exact filesystem child; the writeguard checks those again before
// effects. This method pins and verifies the actual block device and signature.
func (System) LegacyTable(ctx context.Context, disk inventory.Resource) (GPT, error) {
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return GPT{}, err
	}
	defer release()
	size, sector, err := geometry(disk)
	if err != nil || (disk.Kind != "disk" && disk.Kind != "md") || inventory.MDLayoutIssue(disk) != "" || disk.PartitionTable != "" || disk.Filesystem != "ext4" || !disk.Identity.Reliable || !dataFilesystemUUID("ext4", disk.Details["filesystemUUID"]) {
		return GPT{}, errors.New("LEGACY_WHOLE_DEVICE_UNVERIFIED: 整盘文件系统身份未核实")
	}
	fd, err := unix.Open(disk.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return GPT{}, err
	}
	file := os.NewFile(uintptr(fd), disk.CurrentPath)
	defer file.Close()
	if err = checkMBRDescriptor(fd, disk, size, sector); err != nil {
		return GPT{}, err
	}
	fields, err := pinnedBlkid(ctx, file)
	if err != nil {
		return GPT{}, err
	}
	return readLegacyWholeDevice(file, size, sector, disk.Details["filesystemUUID"], fields)
}

// readLegacyWholeDevice requires a single, matching EXT4 signature from the
// pinned blkid probe and rejects MBR/GPT markers. Edge bytes bind the plan to
// the observed old content; they are not required to be zero like a blank disk.
func readLegacyWholeDevice(reader io.ReaderAt, size, sector uint64, uuid string, fields map[string]string) (GPT, error) {
	invalid := func() (GPT, error) {
		return GPT{}, errors.New("LEGACY_WHOLE_DEVICE_UNVERIFIED: 原整盘 EXT4 或分区表签名未核实")
	}
	if size < 32*1024*1024 || size > uint64(^uint64(0)>>1) || (sector != 512 && sector != 4096) || size%sector != 0 || fields["PTTYPE"] != "" || fields["TYPE"] != "ext4" || fields["USAGE"] != "filesystem" || !dataFilesystemUUID("ext4", uuid) || !strings.EqualFold(fields["UUID"], uuid) {
		return invalid()
	}
	const edge = 1024 * 1024
	data := make([]byte, 2*edge)
	if _, err := reader.ReadAt(data[:edge], 0); err != nil {
		return GPT{}, err
	}
	if _, err := reader.ReadAt(data[edge:], int64(size-edge)); err != nil {
		return GPT{}, err
	}
	if data[510] == 0x55 && data[511] == 0xaa {
		return invalid()
	}
	for _, offset := range []uint64{512, sector, size - 512, size - sector} {
		at := offset
		if at >= size-edge {
			at = edge + offset - (size - edge)
		}
		if string(data[at:at+8]) == "EFI PART" {
			return invalid()
		}
	}
	// "empty:" means that there is no GPT to compare at the mklabel boundary.
	// It does not claim the disk has no data. The legacy proof and explicit
	// release operation authorize that one destructive transition instead.
	return emptyGPT(size, sector, "empty:legacy:"+digest(data)), nil
}
