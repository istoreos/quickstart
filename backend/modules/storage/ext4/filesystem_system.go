package ext4

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"golang.org/x/sys/unix"
)

// Read UUID/type from the pinned source, not from a /dev path that can be
// replaced between preflight and mount. Kernel diskseq detects recycled nodes.
func validatePinnedFilesystem(ctx context.Context, fd int, resource inventory.Resource, b writeguard.FilesystemBinding) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	actual := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK || resource.CurrentPath != b.Path || actual != b.MajorMinor {
		return errors.New("SOURCE_DEVICE_CHANGED")
	}
	var size uint64
	_, _, sizeErr := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&size)))
	if sizeErr != 0 || strconv.FormatUint(size, 10) != b.Bytes {
		return errors.New("SOURCE_CAPACITY_CHANGED")
	}
	if b.BootID != "" {
		raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if err != nil || strings.TrimSpace(string(raw)) != b.BootID {
			return errors.New("SOURCE_BOOT_CHANGED")
		}
	}
	if b.DiskSequence != "" {
		var sequence uint64
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETDISKSEQ, uintptr(unsafe.Pointer(&sequence)))
		if errno != 0 {
			return fmt.Errorf("SOURCE_INSTANCE_UNKNOWN: %w", errno)
		}
		if strconv.FormatUint(sequence, 10) != b.DiskSequence {
			return errors.New("SOURCE_INSTANCE_CHANGED")
		}
	}
	duplicate, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(duplicate), "filesystem-proof")
	defer file.Close()
	if b.Filesystem != "" {
		fields, err := pinnedBlkid(ctx, file)
		if err != nil || fields["PTTYPE"] != "" || fields["TYPE"] != b.Filesystem || !dataFilesystemUUID(b.Filesystem, fields["UUID"]) || !strings.EqualFold(fields["UUID"], b.UUID) {
			return errors.New("FILESYSTEM_PROBE_FAILED: 原分区实际文件系统或UUID已变化")
		}
		return nil
	}
	if _, err := ext4info.Read(file, size, b.UUID); err != nil {
		return fmt.Errorf("FILESYSTEM_PROBE_FAILED: %w", err)
	}
	return nil
}
