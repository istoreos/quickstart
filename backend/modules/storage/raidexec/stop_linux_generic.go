//go:build linux && (amd64 || arm64 || arm)

package raidexec

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

// Linux UAPI linux/raid/md_u.h: STOP_ARRAY = _IO(MD_MAJOR,0x32).
// These three supported project targets use asm-generic _IOC_NONE=0. Keep the
// architecture boundary explicit; MIPS/PPC must not inherit this encoding.
func (h *Handle) StopMD(ctx context.Context) error {
	if h.Resource.Kind != "md" {
		return errors.New("RAID_STOP_TARGET_INVALID")
	}
	return lease.Run(ctx, "停止已核实的阵列句柄", func() error {
		if err := geometry(h.file, h.Resource); err != nil {
			return err
		}
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, h.file.Fd(), uintptr(0x0932), 0)
		if errno != 0 {
			return errno
		}
		return nil
	})
}
