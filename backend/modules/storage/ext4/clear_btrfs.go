package ext4

import (
	"context"
	"errors"
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Btrfs stores its superblock magic 0x40 bytes into each of three possible
// mirrors. Clear only those eight-byte signatures on the already pinned,
// exclusively opened partition; this preserves the partition table and size.
func clearBtrfsSignatures(ctx context.Context, file *os.File) error {
	var size uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, file.Fd(), uintptr(unix.BLKGETSIZE64), uintptr(unsafe.Pointer(&size)))
	if errno != 0 {
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return errno
		}
		size = uint64(info.Size())
	}
	const magic = "_BHRfS_M"
	offsets := [...]uint64{64*1024 + 0x40, 64*1024*1024 + 0x40, 256*1024*1024*1024 + 0x40}
	if size < offsets[0]+uint64(len(magic)) {
		return errors.New("BTRFS_CLEAR_RANGE_TOO_SMALL")
	}
	var found []int64
	for _, offset := range offsets {
		if offset+uint64(len(magic)) > size {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		bytes := make([]byte, len(magic))
		if _, err := file.ReadAt(bytes, int64(offset)); err != nil {
			return err
		}
		if string(bytes) == magic {
			found = append(found, int64(offset))
		}
	}
	if len(found) == 0 || found[0] != int64(offsets[0]) {
		return errors.New("BTRFS_CLEAR_SIGNATURE_CHANGED")
	}
	zero := make([]byte, len(magic))
	for _, offset := range found {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n, err := file.WriteAt(zero, offset); err != nil {
			return err
		} else if n != len(zero) {
			return io.ErrShortWrite
		}
	}
	return file.Sync()
}
