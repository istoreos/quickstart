package ext4

import (
	"context"
	"errors"
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ClearHeader is only for a verified, materialized partition inside a signed
// purpose layout. Other filesystems/managed structures still fail the guard.
// This removes initial signatures, not all file data or a secure erase.
func (system System) ClearHeader(ctx context.Context, intent BlockIntent) error {
	return system.RunBlock(ctx, "清除已确认新分区内的旧签名（非安全擦除）", "clear-header", intent)
}
func clearHeader(ctx context.Context, file *os.File) error {
	var size uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, file.Fd(), uintptr(unix.BLKGETSIZE64), uintptr(unsafe.Pointer(&size)))
	if errno != 0 {
		return errno
	}
	if size < 16*1024*1024 {
		return errors.New("HEADER_CLEAR_RANGE_TOO_SMALL")
	}
	length := min(size, uint64(32*1024*1024))
	zero := make([]byte, 1024*1024)
	for offset := uint64(0); offset < length; {
		if err := ctx.Err(); err != nil {
			return err
		}
		part := zero[:min(uint64(len(zero)), length-offset)]
		n, err := file.WriteAt(part, int64(offset))
		if err != nil {
			return err
		}
		if n != len(part) {
			return io.ErrShortWrite
		}
		offset += uint64(n)
	}
	return file.Sync()
}
