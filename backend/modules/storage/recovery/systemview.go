package recovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// A system point is mapped and mounted read-only by its own volume owner.
// It keeps its original filesystem UUID, so it is never offered as a normal
// mount or application target. The shared host lease covers its whole lifetime.
type SystemViews struct {
	Points    SystemPoints
	Workspace appvolume.Binding
}

func (n SystemViews) Guard(ctx context.Context) error {
	file, _, e := OpenDirectory(ctx, n.Points.Reader, n.Workspace)
	if e == nil {
		file.Close()
	}
	return e
}
func (n SystemViews) registered(r ViewRecord) (SystemPoint, error) {
	if r.System == nil || r.Source.Owner != "system" || r.Point.Owner != "system" || r.System.Point.ID != r.Point.ID || r.System.Point.SourceID != r.Source.ID || r.System.SnapshotUUID == "" {
		return SystemPoint{}, errors.New("RECOVERY_SYSTEM_VIEW_RECORD_INVALID")
	}
	st, _, e := n.Points.load()
	if e != nil {
		return SystemPoint{}, e
	}
	for _, record := range st.Records {
		if record.Point.ID == r.Point.ID {
			if !reflect.DeepEqual(record, *r.System) || record.Point.State != "available" {
				return record, errors.New("RECOVERY_SYSTEM_VIEW_POINT_CHANGED")
			}
			return record, nil
		}
	}
	return SystemPoint{}, errors.New("RECOVERY_SYSTEM_VIEW_POINT_MISSING")
}
func (n SystemViews) Prepare(ctx context.Context, path string, r *ViewRecord, save func() error) error {
	if e := n.Guard(ctx); e != nil {
		return e
	}
	record, _, e := n.Points.record(ctx, r.Source.ID, r.Point.ID)
	if e != nil {
		return e
	}
	if record.Point.State != "available" || !reflect.DeepEqual(record.Point, r.Point) {
		return errors.New("RECOVERY_SYSTEM_VIEW_POINT_CHANGED")
	}
	// Record intent before activation; a crash before mount or mount-ID save
	// is still collectible from the exact owner/LV proof, never from its name.
	r.System = &record
	if e = save(); e != nil {
		return e
	}
	session, e := n.Points.session(ctx, record.Pool, record.Volume)
	if e != nil {
		return e
	}
	defer session.Close()
	resource, e := session.ActivateRecoverySnapshot(ctx, record.Pool, record.Volume, record.Point.ID, record.SnapshotUUID)
	if e != nil {
		return e
	}
	fd, e := unix.Open(resource.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return e
	}
	block := os.NewFile(uintptr(fd), resource.CurrentPath)
	defer block.Close()
	var stat unix.Stat_t
	if e = unix.Fstat(fd, &stat); e != nil {
		return e
	}
	device := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
	readOnly, e := unix.IoctlGetInt(fd, unix.BLKROGET)
	if e != nil || readOnly != 1 || stat.Mode&unix.S_IFMT != unix.S_IFBLK || device != resource.Details["majorMinor"] {
		return errors.New("RECOVERY_SYSTEM_VIEW_BLOCK_CHANGED")
	}
	size, e := strconv.ParseUint(record.Volume.ReservationBytes, 10, 64)
	if e != nil {
		return e
	}
	if _, e = ext4info.Read(block, size, record.Volume.FSUUID); e != nil {
		return e
	}
	r.MountDevice = device
	if e = save(); e != nil {
		return e
	}
	target := filepath.Join(path, "view")
	if e = os.Mkdir(target, 0700); e != nil {
		return e
	}
	if e = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", fd), target, "ext4", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "noload"); e != nil {
		return e
	}
	mount, e := systemViewMount(path, *r)
	if e != nil {
		return e
	}
	r.MountID = mount.ID
	return save()
}
func systemViewMount(path string, r ViewRecord) (appmount.Mount, error) {
	var empty appmount.Mount
	file, e := appmount.Open(filepath.Join(path, "view"), false)
	if e != nil {
		return empty, e
	}
	defer file.Close()
	mount, e := appmount.Location(file)
	if e != nil {
		return empty, e
	}
	var stat unix.Statfs_t
	if e = unix.Fstatfs(int(file.Fd()), &stat); e != nil {
		return empty, e
	}
	if mount.Target != filepath.Join(path, "view") || mount.Root != "/" || r.MountDevice == "" || mount.Device != r.MountDevice || r.MountID != 0 && r.BootID == bootID() && mount.ID != r.MountID || stat.Type != unix.EXT4_SUPER_MAGIC || stat.Flags&unix.ST_RDONLY == 0 || !strings.Contains(","+mount.Options+",", ",ro,") {
		return empty, errors.New("RECOVERY_SYSTEM_VIEW_MOUNT_CHANGED")
	}
	return mount, nil
}
func (n SystemViews) Directory(path string, r ViewRecord) (string, error) {
	if _, e := n.registered(r); e != nil {
		return "", e
	}
	if _, e := systemViewMount(path, r); e != nil {
		return "", e
	}
	return filepath.Join(path, "view"), nil
}
func (n SystemViews) Cleanup(ctx context.Context, path string, r ViewRecord) error {
	if e := n.Guard(ctx); e != nil {
		return e
	}
	if r.System == nil {
		return noNestedMounts(path)
	}
	record, e := n.registered(r)
	if e != nil {
		return e
	}
	file, e := appmount.Open(filepath.Join(path, "view"), false)
	if e == nil {
		mount, e := appmount.Location(file)
		file.Close()
		if e != nil {
			return e
		}
		if mount.Target == filepath.Join(path, "view") {
			if _, e = systemViewMount(path, r); e != nil {
				return e
			}
			if e = unix.Unmount(filepath.Join(path, "view"), 0); e != nil {
				return e
			}
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	session, e := n.Points.session(ctx, record.Pool, record.Volume)
	if e != nil {
		return e
	}
	defer session.Close()
	return session.DeactivateRecoverySnapshot(ctx, record.Pool, record.Volume, record.Point.ID, record.SnapshotUUID)
}

// A single registry of lease records can contain both owner kinds. Selection
// is closed over the supported owners; a record cannot inject a command.
type OwnedViews struct {
	Reader    Reader
	Workspace appvolume.Binding
}

func (n OwnedViews) Guard(ctx context.Context) error {
	file, _, e := OpenDirectory(ctx, n.Reader, n.Workspace)
	if e == nil {
		file.Close()
	}
	return e
}
func (n OwnedViews) driver(r ViewRecord) (ViewDriver, error) {
	switch r.Source.Owner {
	case "lighthost":
		return ImageViews{Reader: n.Reader, Workspace: n.Workspace}, nil
	case "system":
		return SystemViews{Points: SystemPoints{Reader: n.Reader, Ownership: ownership.Store{Path: ownership.Path}}, Workspace: n.Workspace}, nil
	}
	return nil, errors.New("RECOVERY_VIEW_OWNER_UNSUPPORTED")
}
func (n OwnedViews) Prepare(ctx context.Context, path string, r *ViewRecord, save func() error) error {
	driver, e := n.driver(*r)
	if e != nil {
		return e
	}
	return driver.Prepare(ctx, path, r, save)
}
func (n OwnedViews) Cleanup(ctx context.Context, path string, r ViewRecord) error {
	driver, e := n.driver(r)
	if e != nil {
		return e
	}
	return driver.Cleanup(ctx, path, r)
}
func (n OwnedViews) Directory(path string, r ViewRecord) (string, error) {
	driver, e := n.driver(r)
	if e != nil {
		return "", e
	}
	return driver.(viewDirectory).Directory(path, r)
}
