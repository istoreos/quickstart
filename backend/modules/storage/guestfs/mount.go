package guestfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

type Record struct {
	Layout Layout `json:"layout"`
	Device uint64 `json:"device,string"`
	Inode  uint64 `json:"inode,string"`
}

func Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := exec.LookPath("qemu-img"); err != nil {
		return errors.New("GUEST_QEMU_IMG_MISSING: 缺少 VM 镜像只读转换工具 qemu-img")
	}
	if _, err := exec.LookPath("prlimit"); err != nil {
		return errors.New("GUEST_PRLIMIT_MISSING: 缺少 Incus VM 镜像处理所需的 prlimit 工具")
	}
	raw, err := os.ReadFile("/proc/filesystems")
	if err != nil {
		return errors.New("GUEST_EXT4_UNKNOWN: 无法核对 EXT4 内核能力")
	}
	found := false
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		found = found || len(f) == 1 && f[0] == "ext4"
	}
	if !found {
		return errors.New("GUEST_EXT4_UNSUPPORTED: 内核未提供 EXT4 只读挂载能力")
	}
	fd, err := unix.Open("/dev/loop-control", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errors.New("GUEST_LOOP_UNAVAILABLE: 只读镜像映射能力不可用或权限不足")
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFCHR || unix.Major(st.Rdev) != 10 || unix.Minor(st.Rdev) != 237 {
		return errors.New("GUEST_LOOP_UNKNOWN: 无法核实镜像映射控制设备")
	}
	return nil
}

func Describe(file *os.File, layout Layout) (Record, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &st); err != nil {
		return Record{}, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size <= 0 || layout.Filesystem != "ext4" || layout.Length == 0 || layout.Offset > uint64(st.Size) || layout.Length > uint64(st.Size)-layout.Offset {
		return Record{}, errors.New("GUEST_COPY_IDENTITY_INVALID")
	}
	return Record{Layout: layout, Device: uint64(st.Dev), Inode: st.Ino}, nil
}

func verifyRaw(path string, r Record) (*os.File, error) {
	fd, err := unix.Open(filepath.Join(path, "guest.raw"), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "guest.raw")
	actual, err := Describe(f, r.Layout)
	if err != nil || actual != r {
		f.Close()
		return nil, errors.New("GUEST_COPY_IDENTITY_CHANGED")
	}
	return f, nil
}

// Mount pins a bounded extent in the private raw copy. AUTOCLEAR removes the
// association when its final mount/FD closes, including a crash before mount.
func Mount(path, id string, r Record) error {
	if len(id) != 32 {
		return errors.New("GUEST_VIEW_ID_INVALID")
	}
	if _, err := strconv.ParseUint(id[:16], 16, 64); err != nil {
		return err
	}
	if _, err := strconv.ParseUint(id[16:], 16, 64); err != nil {
		return err
	}
	raw, err := verifyRaw(path, r)
	if err != nil {
		return err
	}
	defer raw.Close()
	control, err := unix.Open("/dev/loop-control", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(control)
	var loop *os.File
	var node string
	if _, e := os.Lstat(filepath.Join(path, "guest-block")); !os.IsNotExist(e) {
		return errors.New("GUEST_VIEW_NODE_OCCUPIED")
	}
	for tries := 0; tries < 16; tries++ {
		number, e := unix.IoctlRetInt(control, unix.LOOP_CTL_GET_FREE)
		if e != nil {
			return e
		}
		if number < 0 || uint64(number) > 0xfffff {
			return errors.New("GUEST_LOOP_NUMBER_INVALID")
		}
		// OpenWrt need not create /dev/loopN for a dynamically allocated minor.
		// Keep the only node we create inside this private, journaled view.
		node = filepath.Join(path, fmt.Sprintf("guest-block-%d", tries))
		if e = unix.Mknod(node, unix.S_IFBLK|0600, int(unix.Mkdev(7, uint32(number)))); e != nil {
			return fmt.Errorf("GUEST_LOOP_NODE_FAILED: %w", e)
		}
		fd, e := unix.Open(node, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if e != nil {
			return fmt.Errorf("GUEST_LOOP_OPEN_FAILED: %w", e)
		}
		config := unix.LoopConfig{Fd: uint32(raw.Fd()), Info: unix.LoopInfo64{Offset: r.Layout.Offset, Sizelimit: r.Layout.Length, Flags: unix.LO_FLAGS_READ_ONLY | unix.LO_FLAGS_AUTOCLEAR}}
		copy(config.Info.File_name[:], "quickstart-guest-"+id)
		e = unix.IoctlLoopConfigure(fd, &config)
		if e == unix.EBUSY {
			unix.Close(fd)
			if e = os.Remove(node); e != nil {
				return e
			}
			continue
		}
		if e != nil {
			unix.Close(fd)
			return fmt.Errorf("GUEST_LOOP_CONFIGURE_FAILED: %w", e)
		}
		loop = os.NewFile(uintptr(fd), "guest-loop")
		break
	}
	if loop == nil {
		return errors.New("GUEST_LOOP_BUSY")
	}
	defer loop.Close()
	if err = os.Rename(node, filepath.Join(path, "guest-block")); err != nil {
		return err
	}
	if err = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", loop.Fd()), filepath.Join(path, "view"), "ext4", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "noload"); err != nil {
		return fmt.Errorf("GUEST_EXT4_MOUNT_FAILED: %w", err)
	}
	return nil
}

func mounted(path string, r Record) (appmount.Mount, error) {
	var zero appmount.Mount
	raw, err := verifyRaw(path, r)
	if err != nil {
		return zero, err
	}
	defer raw.Close()
	view, err := appmount.Open(filepath.Join(path, "view"), false)
	if err != nil {
		return zero, err
	}
	defer view.Close()
	m, err := appmount.Location(view)
	if err != nil {
		return m, err
	}
	if m.Target != filepath.Join(path, "view") || m.Root != "/" {
		return m, errors.New("GUEST_VIEW_MOUNT_CHANGED")
	}
	for _, option := range []string{"ro", "nosuid", "nodev", "noexec"} {
		if !strings.Contains(","+m.Options+",", ","+option+",") {
			return m, errors.New("GUEST_VIEW_NOT_READ_ONLY")
		}
	}
	fd, err := unix.Open(filepath.Join(path, "guest-block"), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return m, err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	err = unix.Fstat(fd, &st)
	if err != nil || st.Mode&unix.S_IFMT != unix.S_IFBLK || unix.Major(st.Rdev) != 7 || m.Device != fmt.Sprintf("7:%d", unix.Minor(st.Rdev)) {
		return m, errors.New("GUEST_VIEW_DEVICE_CHANGED")
	}
	info, err := unix.IoctlLoopGetStatus64(fd)
	if err != nil {
		return m, err
	}
	if info.Device != r.Device || info.Inode != r.Inode || info.Offset != r.Layout.Offset || info.Sizelimit != r.Layout.Length || info.Flags&unix.LO_FLAGS_READ_ONLY == 0 || info.Flags&unix.LO_FLAGS_AUTOCLEAR == 0 {
		return m, errors.New("GUEST_VIEW_BACKING_CHANGED")
	}
	return m, nil
}

func Directory(path string, r Record, mountID uint64, bootID, currentBoot string) (string, error) {
	m, err := mounted(path, r)
	if err != nil {
		return "", err
	}
	if bootID != currentBoot || mountID == 0 || m.ID != mountID {
		return "", errors.New("GUEST_VIEW_MOUNT_ID_CHANGED")
	}
	return filepath.Join(path, "view"), nil
}

func CheckMount(path string, r Record) (appmount.Mount, error) { return mounted(path, r) }

func Unmount(path string, r Record, mountID uint64, bootID, currentBoot string) error {
	view, err := appmount.Open(filepath.Join(path, "view"), false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := appmount.Location(view)
	view.Close()
	if err != nil {
		return err
	}
	if m.Target != filepath.Join(path, "view") {
		return nil
	} // No mount exists, including after reboot.
	if bootID != currentBoot {
		return errors.New("GUEST_VIEW_UNEXPECTED_NEW_BOOT_MOUNT")
	}
	if _, err = mounted(path, r); err != nil {
		return err
	}
	if mountID != 0 && mountID != m.ID {
		return errors.New("GUEST_VIEW_MOUNT_ID_CHANGED")
	}
	return unix.Unmount(filepath.Join(path, "view"), 0)
}
