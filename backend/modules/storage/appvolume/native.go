package appvolume

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"golang.org/x/sys/unix"
	"strings"
)

func (n Native) Directory(_ context.Context, path string) (string, string, uint64, error) {
	f, err := appmount.Open(path, false)
	if err != nil {
		return "", "", 0, err
	}
	defer f.Close()
	m, _, err := appmount.Probe(f)
	if err != nil {
		return "", "", 0, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(int(f.Fd()), &st); err != nil {
		return "", "", 0, err
	}
	return m.Target, m.Root, st.Ino, nil
}
func (n Native) Open(ctx context.Context, b Binding, target bool) (*os.File, uint64, error) {
	return n.open(ctx, b, b, target)
}

// open keeps the path being opened separate from the application target being
// authorized. A shared mount root may be opened to create a private Docker
// child, but the root itself is not the Docker data directory.
func (n Native) open(ctx context.Context, path, proof Binding, target bool) (*os.File, uint64, error) {
	snapshot := n.Reader.Snapshot(ctx, true)
	if err := CheckProof(snapshot, proof, target, n.Purpose); err != nil {
		return nil, 0, err
	}
	f, err := appmount.Open(path.Path, false)
	if err != nil {
		return nil, 0, err
	}
	fail := func(e error) (*os.File, uint64, error) { f.Close(); return nil, 0, e }
	m, free, err := appmount.Probe(f)
	if err != nil {
		return fail(err)
	}
	r, _ := snapshot.Resource(path.ResourceID)
	expectedRelative, relativeErr := filepath.Rel(path.MountPoint, path.Path)
	actualRelative, actualErr := filepath.Rel(m.Target, path.Path)
	// Docker bind-mounts its own root while running and removes that bind on
	// stop. Commit the directory's location inside the same UUID filesystem,
	// allowing only equivalent bind views of that exact directory.
	if m.Device != r.Details["majorMinor"] || relativeErr != nil || actualErr != nil || !appmount.Within(path.Path, m.Target) || filepath.Join(m.Root, actualRelative) != filepath.Join(path.MountRoot, expectedRelative) {
		return fail(errors.New("APP_VOLUME_EXPECTED_MOUNT_MISSING: 真实挂载与确认的UUID来源不符"))
	}
	var st unix.Stat_t
	if err = unix.Fstat(int(f.Fd()), &st); err != nil {
		return fail(err)
	}
	if path.Inode != 0 && path.Inode != st.Ino {
		return fail(errors.New("APP_VOLUME_DIRECTORY_REPLACED"))
	}
	if path.Inode != 0 && st.Mode&0022 != 0 {
		return fail(errors.New("APP_VOLUME_DIRECTORY_UNTRUSTED: data-root不能由其他用户或组写入"))
	}
	if target {
		for _, ancestor := range proof.Ancestry {
			id, _, _ := strings.Cut(ancestor, "|")
			resource, ok := snapshot.Resource(id)
			if ok && resource.Kind == "thin-pool" {
				physical, e := lvm.PoolAvailableBytes(resource)
				if e != nil {
					return fail(e)
				}
				if physical < free {
					free = physical
				}
			}
		}
	}
	return f, free, nil
}
func (n Native) Check(ctx context.Context, b Binding, empty bool) (*string, error) {
	if err := CheckProof(n.Reader.Snapshot(ctx, true), b, true, n.Purpose); err != nil {
		return nil, err
	}
	f, free, err := n.Open(ctx, b, true)
	if os.IsNotExist(err) {
		if !empty {
			return nil, err
		}
		r, _ := n.Reader.Snapshot(ctx, true).Resource(b.ResourceID)
		if len(r.Mounts) == 0 {
			return nil, nil
		}
		parent := b
		parent.Path = b.MountPoint
		parent.Inode = 0
		f, free, err = n.open(ctx, parent, b, true)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		value := strconv.FormatUint(free, 10)
		return &value, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if empty {
		names, e := f.Readdirnames(1)
		if e != io.EOF || len(names) > 0 {
			return nil, errors.New("APP_VOLUME_TARGET_NOT_EMPTY: 请选择新的空目录；不自动覆盖已有数据")
		}
	}
	value := strconv.FormatUint(free, 10)
	return &value, nil
}
func (n Native) Prepare(ctx context.Context, target Binding) (Binding, error) {
	return n.prepare(ctx, target, true)
}

// PrepareExisting keeps an already populated directory intact. The caller
// must separately qualify its contents before using it as an application root.
func (n Native) PrepareExisting(ctx context.Context, target Binding) (Binding, error) {
	return n.prepare(ctx, target, false)
}

func (n Native) prepare(ctx context.Context, target Binding, empty bool) (Binding, error) {
	var err error
	if err = CheckProof(n.Reader.Snapshot(ctx, true), target, true, n.Purpose); err != nil {
		return target, err
	}
	r, _ := n.Reader.Snapshot(ctx, true).Resource(target.ResourceID)
	if len(r.Mounts) == 0 {
		if err = n.MountExisting(ctx, target, true); err != nil {
			return target, err
		}
	}
	// Check the mounted parent before creating any data directory: never create
	// even an empty docker directory on overlay when a disk is absent.
	parent := target
	parent.Path = parent.MountPoint
	parent.Inode = 0
	f, _, err := n.open(ctx, parent, target, true)
	if err != nil {
		return target, err
	}
	defer f.Close()
	// Retry persistence even when an earlier attempt mounted successfully but
	// failed to save fstab. Existing manual mounts also need the UUID contract
	// before this application can promise safe boot readiness.
	if err = (ext4.System{}).Fstab(ctx, target.UUID, target.MountPoint, true); err != nil {
		return target, err
	}
	if err = (ext4.System{}).CheckFstab(ctx, target.UUID, target.MountPoint); err != nil {
		return target, err
	}
	relative, e := filepath.Rel(target.MountPoint, target.Path)
	if e != nil {
		return target, e
	}
	f, err = appmount.OpenAt(f, relative, true)
	if err != nil {
		return target, err
	}
	defer f.Close()
	if empty {
		names, e := f.Readdirnames(1)
		if e != io.EOF || len(names) > 0 {
			return target, errors.New("APP_VOLUME_TARGET_NOT_EMPTY")
		}
	}
	var st unix.Stat_t
	if err = unix.Fstat(int(f.Fd()), &st); err != nil {
		return target, err
	}
	result := target
	result.Inode = st.Ino
	if _, err = n.Check(ctx, result, empty); err != nil {
		return result, err
	}
	return result, nil
}

// mountExisting does not create a filesystem or a data-root directory. The
// verified block FD remains open throughout the mount and subsequent UUID read.
func (n Native) MountExisting(ctx context.Context, b Binding, persist bool) error {
	if err := CheckProof(n.Reader.Snapshot(ctx, true), b, true, n.Purpose); err != nil {
		return err
	}
	r, ok := n.Reader.Snapshot(ctx, true).Resource(b.ResourceID)
	if !ok || len(r.Mounts) != 0 {
		return errors.New("APP_VOLUME_MOUNT_STATE_CHANGED")
	}
	var err error
	// Keep the verified block open until after mounting. An unmounted LV
	// or loop node cannot be silently rebound between UUID read and mount.
	fd, e := unix.Open(r.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return e
	}
	block := os.NewFile(uintptr(fd), r.CurrentPath)
	defer block.Close()
	var stat unix.Stat_t
	if e = unix.Fstat(fd, &stat); e != nil {
		return e
	}
	device := strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10) + ":" + strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10)
	var size uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&size)))
	if errno != 0 || stat.Mode&unix.S_IFMT != unix.S_IFBLK || device != r.Details["majorMinor"] {
		return errors.New("APP_VOLUME_MOUNT_SOURCE_CHANGED")
	}
	if _, e = ext4info.Read(block, size, b.UUID); e != nil {
		return e
	}
	system := ext4.System{}
	intent := ext4.MountIntent{UUID: b.UUID, Source: r.CurrentPath, Target: b.MountPoint, RestoreOnly: !persist}
	if !persist {
		if err = system.CheckFstab(ctx, b.UUID, b.MountPoint); err != nil {
			return err
		}
	}
	if err = system.CheckMount(ctx, intent); err != nil {
		return err
	}
	if err = system.Mount(ctx, r, b.MountPoint); err != nil {
		return err
	}
	if persist {
		if err = system.Fstab(ctx, b.UUID, b.MountPoint, true); err != nil {
			return err
		}
	}
	return nil
}
