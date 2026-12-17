package ext4

import (
	"context"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

// GrowMounted extends only the filesystem on the caller's already pinned
// block device. The owning workflow admits the volume and verifies LV growth.
// Online resize2fs relies on mtab source names, which cannot identify our
// descriptor-based mounts after the mounting process exits. Use the same
// kernel resize ioctl on a separately verified, pinned mount instead.
func GrowMounted(ctx context.Context, block *os.File, path, uuid string, bytes uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !appmount.Clean(path) {
		return errors.New("MOUNT_PATH_INVALID")
	}
	if err := mountPath(path); err != nil {
		return err
	}
	var source unix.Stat_t
	if err := unix.Fstat(int(block.Fd()), &source); err != nil {
		return err
	}
	if source.Mode&unix.S_IFMT != unix.S_IFBLK {
		return errors.New("EXT4_GROW_BLOCK_REQUIRED")
	}
	info, err := ext4info.Read(block, bytes, uuid)
	if err != nil {
		return err
	}
	if bytes%info.BlockBytes != 0 || bytes < info.Bytes || info.State&2 != 0 {
		return errors.New("EXT4_GROW_GEOMETRY_OR_HEALTH_CHANGED")
	}
	directory, err := appmount.Open(path, false)
	if err != nil {
		return err
	}
	defer directory.Close()
	mount, _, err := appmount.Probe(directory)
	if err != nil {
		return err
	}
	device := fmt.Sprintf("%d:%d", unix.Major(uint64(source.Rdev)), unix.Minor(uint64(source.Rdev)))
	if mount.Target != path || mount.Root != "/" || mount.Device != device {
		return errors.New("EXT4_GROW_MOUNT_CHANGED")
	}
	blocks := bytes / info.BlockBytes
	return lease.Run(ctx, "单独在线扩展已核实的EXT4文件系统", func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Linux EXT4_IOC_RESIZE_FS = _IOW('f', 16, __u64). The pinned mount
		// keeps the real filesystem busy; no force, remount or fsck is used.
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, directory.Fd(), 0x40086610, uintptr(unsafe.Pointer(&blocks)))
		if errno != 0 {
			return fmt.Errorf("EXT4_ONLINE_GROW_FAILED: %w", errno)
		}
		return nil
	})
}
