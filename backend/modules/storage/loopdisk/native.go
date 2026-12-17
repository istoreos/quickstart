package loopdisk

import (
	"context"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Native struct{ Reader Reader }

func (Native) Prerequisites() error {
	info, e := os.Stat("/dev/loop-control")
	if e != nil || info.Mode()&os.ModeDevice == 0 {
		return errors.New("LOOP_KERNEL_MISSING: 未发现loop内核控制设备")
	}
	var uname unix.Utsname
	if e = unix.Uname(&uname); e != nil {
		return e
	}
	release := strings.Split(unix.ByteSliceToString(uname.Release[:]), ".")
	if len(release) < 2 {
		return errors.New("LOOP_KERNEL_UNKNOWN")
	}
	major, _ := strconv.Atoi(release[0])
	minor, _ := strconv.Atoi(release[1])
	if major < 5 || major == 5 && minor < 8 {
		return errors.New("LOOP_CONFIGURE_UNSUPPORTED: 当前内核未确认原子关联接口，需Linux5.8以上")
	}
	return nil
}
func (Native) Carrier(ctx context.Context, s inventory.Snapshot, d Draft) (filebacking.Carrier, error) {
	var c filebacking.Carrier
	r, ok := s.Resource(d.ResourceID)
	if !ok || r.Kind != "filesystem" || r.Filesystem != "ext4" || r.ReadOnly || r.Protected || r.ReadState != inventory.Fresh || len(r.Mounts) == 0 {
		return c, errors.New("LOOP_CARRIER_REQUIRED: 请选择已挂载、可写的普通EXT4存储")
	}
	mount := d.MountPoint
	if mount == "" {
		mount = r.Mounts[0]
	}
	found := false
	for _, path := range r.Mounts {
		if path == mount {
			found = true
		}
	}
	if !found || !strings.HasPrefix(mount, "/mnt/") {
		return c, errors.New("LOOP_CARRIER_MOUNT_INVALID")
	}
	root, e := appmount.Open(mount, false)
	if e != nil {
		return c, e
	}
	defer root.Close()
	m, _, e := appmount.Probe(root)
	if e != nil {
		return c, e
	}
	if m.Device != r.Details["majorMinor"] {
		return c, errors.New("LOOP_CARRIER_MOUNT_CHANGED")
	}
	b, e := appvolume.Proof(s, r.ID, mount, m.Target, m.Root, false, "docker")
	if e != nil {
		return c, e
	}
	var stat unix.Stat_t
	if e = unix.Fstat(int(root.Fd()), &stat); e != nil {
		return c, e
	}
	c = filebacking.Carrier{ResourceID: r.ID, Identity: b.Identity, UUID: b.UUID, MountPoint: mount, MountRoot: m.Root, Ancestry: b.Ancestry, RootInode: stat.Ino}
	_, e = filebacking.ProbeCarrier(root, c)
	return c, e
}
func (n Native) checkCarrier(ctx context.Context, s inventory.Snapshot, c filebacking.Carrier) error {
	current, e := n.Carrier(ctx, s, Draft{ResourceID: c.ResourceID, MountPoint: c.MountPoint})
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(current, c) {
		return errors.New("LOOP_CARRIER_IDENTITY_CHANGED")
	}
	return nil
}
func (Native) Inspect(_ context.Context, image filebacking.Image) (Item, error) {
	item := Item{Image: image, Devices: []string{}, Consumers: []string{}, State: "detached"}
	parent, _, e := filebacking.OpenParent(image, false)
	if e != nil {
		return item, e
	}
	defer parent.Close()
	// Import discovery reads only; enrolment is deferred until the task holds its lease.
	if image.Bytes == "" {
		fd, e := unix.Openat(int(parent.Fd()), filepath.Base(image.Path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return item, e
		}
		f := os.NewFile(uintptr(fd), image.Path)
		defer f.Close()
		var stat unix.Stat_t
		if e = unix.Fstat(fd, &stat); e != nil {
			return item, e
		}
		image.Bytes = strconv.FormatInt(stat.Size, 10)
		if _, e = filebacking.Inspect(f, image); e != nil {
			return item, e
		}
		image.Inode = stat.Ino
		var pst unix.Stat_t
		if e = unix.Fstat(int(parent.Fd()), &pst); e != nil {
			return item, e
		}
		image.ParentInode = pst.Ino
		item.Image = image
		item.Devices, e = filebacking.Mappings(f)
		item.AllocatedBytes = strconv.FormatInt(stat.Blocks*512, 10)
		return item, e
	}
	f, e := filebacking.OpenFile(parent, image, !image.ReadOnly)
	if e != nil {
		return item, e
	}
	defer f.Close()
	var stat unix.Stat_t
	if e = unix.Fstat(int(f.Fd()), &stat); e != nil {
		return item, e
	}
	item.AllocatedBytes = strconv.FormatInt(stat.Blocks*512, 10)
	item.Devices, e = filebacking.Mappings(f)
	if e != nil {
		return item, e
	}
	if len(item.Devices) > 1 {
		return item, errors.New("LOOP_MULTIPLE_BINDINGS: 同一镜像存在多个关联")
	}
	if len(item.Devices) == 1 {
		info, e := filebacking.ReadLoop(filepath.Base(item.Devices[0]))
		if e != nil {
			return item, e
		}
		if !filebacking.OptionsMatch(info, image) {
			return item, errors.New("LOOP_OPTIONS_CHANGED: 内核关联模式已变化或解除仍待完成")
		}
		item.State = "attached"
	}
	return item, nil
}
func busy(s inventory.Snapshot, devices []string) ([]string, error) {
	ids := map[string]bool{}
	for _, r := range s.Resources {
		for _, path := range devices {
			if r.CurrentPath == path && r.Kind == "disk" {
				ids[r.ID] = true
			}
		}
	}
	if len(devices) > 0 && len(ids) != len(devices) {
		return nil, errors.New("LOOP_INVENTORY_PENDING: 设备事实尚未读取，请刷新")
	}
	for changed := true; changed; {
		changed = false
		for _, r := range s.Resources {
			if ids[r.ID] {
				continue
			}
			for _, parent := range r.Parents {
				if ids[parent] {
					ids[r.ID] = true
					changed = true
					break
				}
			}
		}
	}
	users := map[string]bool{}
	for _, r := range s.Resources {
		if !ids[r.ID] {
			continue
		}
		if r.ReadState != inventory.Fresh || r.Details["holdersState"] == "unknown" {
			return nil, errors.New("LOOP_USAGE_UNKNOWN: 使用关系尚未核实")
		}
		if r.Protected {
			users["系统或swap正在使用"] = true
		}
		if len(r.Mounts) > 0 {
			users["已挂载："+strings.Join(r.Mounts, "、")] = true
		}
		if r.Kind == "md" || r.Kind == "vg" || r.Kind == "lv" || r.Kind == "thin-pool" || r.Details["pvUUID"] != "" {
			users["已有RAID或LVM结构："+r.Name] = true
		}
		if r.Owner == "incus" {
			users["LightHost/Incus正在管理"] = true
		}
		for _, c := range r.Consumers {
			if strings.HasPrefix(c.ID, "app:") || strings.HasPrefix(c.ID, "holder:") {
				users[c.Purpose] = true
			}
		}
	}
	out := []string{}
	for user := range users {
		out = append(out, user)
	}
	sort.Strings(out)
	return out, nil
}
func (n Native) Validate(ctx context.Context, s inventory.Snapshot, p Parameters) error {
	if !filebacking.IDPattern.MatchString(p.Image.ID) {
		return errors.New("LOOP_IMAGE_ID_INVALID")
	}
	if p.Action != "create" && p.Action != "import" && (p.Image.Inode == 0 || p.Image.ParentInode == 0) {
		return errors.New("LOOP_PARTIAL_IDENTITY: 原任务未完成镜像身份登记，保留现场并先核对原任务")
	}
	if e := n.checkCarrier(ctx, s, p.Image.Carrier); e != nil {
		return e
	}
	if !appmount.Clean(p.Image.Path) || !appmount.Within(p.Image.Path, p.Image.Carrier.MountPoint) || filepath.Dir(p.Image.Path) == p.Image.Carrier.MountPoint {
		return errors.New("LOOP_PATH_INVALID: 镜像需放在所选存储的可信子目录")
	}
	for _, r := range s.Resources {
		for _, c := range r.Consumers {
			if strings.HasPrefix(c.ID, "app:loopdisk:") {
				continue
			}
			if appmount.Clean(c.Destination) && (appmount.Within(p.Image.Path, c.Destination) || appmount.Within(c.Destination, p.Image.Path)) {
				return errors.New("LOOP_APPLICATION_PATH: 镜像不能放入其他应用管理的目录")
			}
		}
	}
	if p.Action == "create" {
		if p.Image.Purpose == "data" && p.Allocation != "reserved" {
			return errors.New("LOOP_DATA_RESERVATION_REQUIRED: 数据用途需预留完整镜像空间")
		}
		root, e := appmount.Open(p.Image.Carrier.MountPoint, false)
		if e != nil {
			return e
		}
		defer root.Close()
		free, e := filebacking.ProbeCarrier(root, p.Image.Carrier)
		if e != nil {
			return e
		}
		size, e := strconv.ParseUint(p.Image.Bytes, 10, 64)
		if e != nil {
			return e
		}
		required := uint64(64 * 1024 * 1024)
		if p.Allocation == "reserved" {
			required += size
		}
		if free < required {
			return errors.New("LOOP_CARRIER_FULL: 承载存储实际空间不足，需保留64MiB余量")
		}
		if _, e = os.Lstat(p.Image.Path); !os.IsNotExist(e) {
			return errors.New("LOOP_PATH_EXISTS: 目标文件已存在或未能核实")
		}
		return nil
	}
	image := p.Image
	// An import preview has pinned inode facts but has not yet written the identity xattr.
	if p.Action == "import" {
		image.Inode = 0
		image.ParentInode = 0
		image.Bytes = ""
	}
	item, e := n.Inspect(ctx, image)
	if e != nil {
		return e
	}
	if p.Action == "import" && (item.Image.Inode != p.Image.Inode || item.Image.Bytes != p.Image.Bytes || item.Image.ParentInode != p.Image.ParentInode) {
		return errors.New("LOOP_IMPORT_CHANGED")
	}
	if p.Action == "attach" || p.Action == "import" {
		if len(item.Devices) != 0 {
			return errors.New("LOOP_ALREADY_ASSOCIATED: 镜像已有设备关联")
		}
		return nil
	}
	if p.Action == "delete" && !p.Image.Created {
		return errors.New("LOOP_EXTERNAL_FILE: 不能删除外部镜像")
	}
	if p.Action == "detach" {
		if len(item.Devices) != 1 {
			return errors.New("LOOP_NOT_ATTACHED: 未确认唯一设备关联")
		}
		users, e := busy(s, item.Devices)
		if e != nil {
			return e
		}
		if len(users) > 0 {
			return fmt.Errorf("LOOP_BUSY: %s", strings.Join(users, "；"))
		}
		return nil
	}
	if p.Action == "forget" || p.Action == "delete" {
		if len(item.Devices) != 0 {
			return errors.New("LOOP_STILL_ATTACHED: 请先解除设备关联")
		}
		entries, e := fstab(ctx)
		if e != nil {
			return e
		}
		for _, entry := range entries {
			if entry.Enabled == "0" {
				continue
			}
			for _, uuid := range image.Filesystems {
				if strings.EqualFold(entry.UUID, uuid) {
					return fmt.Errorf("LOOP_MOUNT_CONFIGURED: %s 仍有开机挂载配置，请先在系统挂载设置停用", entry.Target)
				}
			}
		}
		return nil
	}
	return errors.New("LOOP_ACTION_INVALID")
}
func (n Native) Execute(ctx context.Context, p Parameters) (image filebacking.Image, err error) {
	image = p.Image
	if !lease.Held(ctx) {
		return image, errors.New("LOOP_LEASE_REQUIRED")
	}
	err = lease.Run(ctx, actions[p.Action], func() error {
		parent, _, e := filebacking.OpenParent(image, p.Action == "create")
		if e != nil {
			return e
		}
		defer parent.Close()
		var pst unix.Stat_t
		if e = unix.Fstat(int(parent.Fd()), &pst); e != nil {
			return e
		}
		image.ParentInode = pst.Ino
		var f *os.File
		if p.Action == "create" {
			fd, e := unix.Openat(int(parent.Fd()), filepath.Base(image.Path), unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
			if e != nil {
				return e
			}
			f = os.NewFile(uintptr(fd), image.Path)
			defer f.Close()
			var st unix.Stat_t
			if e = unix.Fstat(fd, &st); e != nil {
				return e
			}
			image.Inode = st.Ino
			if e = unix.Fsetxattr(fd, filebacking.Attribute, []byte(image.ID), unix.XATTR_CREATE); e != nil {
				return e
			}
			size, _ := strconv.ParseInt(image.Bytes, 10, 64)
			if e = f.Truncate(size); e != nil {
				return e
			}
			if p.Allocation == "reserved" {
				if e = unix.Fallocate(fd, 0, 0, size); e != nil {
					return e
				}
			}
			if e = f.Sync(); e != nil {
				return e
			}
			if e = parent.Sync(); e != nil {
				return e
			}
		} else if p.Action == "import" {
			copy := image
			copy.Inode = 0
			f, e = filebacking.OpenFile(parent, copy, !image.ReadOnly)
			if e != nil {
				return e
			}
			defer f.Close()
			var st unix.Stat_t
			if e = unix.Fstat(int(f.Fd()), &st); e != nil || st.Ino != image.Inode {
				return errors.New("LOOP_IMPORT_CHANGED")
			}
			if e = unix.Fsetxattr(int(f.Fd()), filebacking.Attribute, []byte(image.ID), 0); e != nil {
				return e
			}
			if e = f.Sync(); e != nil {
				return e
			}
		} else {
			f, e = filebacking.OpenFile(parent, image, !image.ReadOnly)
			if e != nil {
				return e
			}
			defer f.Close()
		}
		switch p.Action {
		case "create", "import", "attach":
			if image.AutoAttach {
				if e = InstallBootSupport(); e != nil {
					return e
				}
			}
			if _, e = filebacking.Attach(f, image); e != nil {
				return e
			}
			image.Phase = "attached"
		case "detach":
			devices, e := filebacking.Mappings(f)
			if e != nil || len(devices) != 1 {
				return errors.New("LOOP_BINDING_CHANGED")
			}

			if e = filebacking.Detach(devices[0], f); e != nil {
				return e
			}
			for attempt := 0; attempt < 20; attempt++ {
				devices, e = filebacking.Mappings(f)
				if e != nil {
					return e
				}
				if len(devices) == 0 {
					image.Phase = "detached"
					image.AutoAttach = false
					return nil
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
			return errors.New("LOOP_DETACH_PENDING: 内核引用尚未释放，保留文件并核对原任务")
		case "forget":
			image.Phase = "forgotten"
		case "delete":
			if !image.Created {
				return errors.New("LOOP_EXTERNAL_FILE")
			}
			devices, e := filebacking.Mappings(f)
			if e != nil {
				return e
			}
			if len(devices) > 0 {
				return errors.New("LOOP_STILL_ATTACHED")
			}
			name := filepath.Base(image.Path)
			quarantine := "." + image.ID + ".deleting"
			if e = unix.Renameat2(int(parent.Fd()), name, int(parent.Fd()), quarantine, unix.RENAME_NOREPLACE); e != nil {
				return e
			}
			var st unix.Stat_t
			e = unix.Fstatat(int(parent.Fd()), quarantine, &st, unix.AT_SYMLINK_NOFOLLOW)
			if e != nil || st.Ino != image.Inode || st.Mode&unix.S_IFMT != unix.S_IFREG {
				_ = unix.Renameat2(int(parent.Fd()), quarantine, int(parent.Fd()), name, unix.RENAME_NOREPLACE)
				return errors.New("LOOP_DELETE_CHANGED: 未删除身份不符的文件")
			}
			if e = unix.Unlinkat(int(parent.Fd()), quarantine, 0); e != nil {
				return e
			}
			if e = parent.Sync(); e != nil {
				return e
			}
			image.Phase = "deleted"
		default:
			return errors.New("LOOP_ACTION_INVALID")
		}
		return nil
	})
	return image, err
}
