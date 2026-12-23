package freeze

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

const GuardPath = "/usr/sbin/quickstart"

// Linux uapi linux/fs.h: _IOWR('X',119/120,int). The supported amd64,
// arm64 and ARM EABI targets share this ioctl encoding.
const ioctlThaw = 0xc0045878

type Native struct{ Guard string }

func (n Native) guard() string {
	if n.Guard != "" {
		return n.Guard
	}
	return GuardPath
}
func (n Native) available(ctx context.Context, mode, protocol string) error {
	var info unix.Stat_t
	if e := unix.Lstat(n.guard(), &info); e != nil || info.Uid != 0 || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Mode&0022 != 0 || info.Mode&0100 == 0 || info.Size <= 0 || info.Size > 64*1024*1024 {
		return errors.New("FREEZE_GUARD_UNAVAILABLE: 冻结保护程序尚未就绪")
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, n.guard(), "storage-internal", mode)
	cmd.WaitDelay = 200 * time.Millisecond
	out := &commandOutput{}
	cmd.Stdout = out
	if e := cmd.Run(); e != nil || strings.TrimSpace(string(out.data)) != protocol {
		return errors.New("FREEZE_GUARD_UNAVAILABLE: 冻结保护协议尚未就绪")
	}
	return nil
}
func directory(file *os.File) error {
	info, e := file.Stat()
	if e != nil || !info.IsDir() {
		return errors.New("FREEZE_DIRECTORY_REQUIRED")
	}
	_, _, e = appmount.Probe(file)
	return e
}
func ioctl(file *os.File, request uintptr) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, file.Fd(), request, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
func Thaw(file *os.File) error {
	if e := directory(file); e != nil {
		return e
	}
	return ioctl(file, ioctlThaw)
}
