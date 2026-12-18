package filebacking

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"golang.org/x/sys/unix"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func ProbeCarrier(root *os.File, c Carrier) (uint64, error) {
	m, free, e := appmount.Probe(root)
	if e != nil {
		return 0, e
	}
	if m.Target != c.MountPoint || m.Root != c.MountRoot || !strings.HasPrefix(c.MountPoint, "/mnt/") {
		return 0, errors.New("LOOP_CARRIER_CHANGED: 镜像承载挂载不符")
	}
	var st unix.Stat_t
	if e = unix.Fstat(int(root.Fd()), &st); e != nil {
		return 0, e
	}
	if c.RootInode != 0 && c.RootInode != st.Ino {
		return 0, errors.New("LOOP_CARRIER_REPLACED")
	}
	raw, e := os.ReadFile("/sys/dev/block/" + m.Device + "/uevent")
	if e != nil {
		return 0, e
	}
	name := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "DEVNAME=") {
			name = strings.TrimPrefix(line, "DEVNAME=")
		}
	}
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") {
		return 0, errors.New("LOOP_CARRIER_DEVICE_UNKNOWN")
	}
	fd, e := unix.Open("/dev/"+name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if e != nil {
		return 0, e
	}
	block := os.NewFile(uintptr(fd), name)
	defer block.Close()
	if e = unix.Fstat(fd, &st); e != nil || st.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(st.Rdev)), unix.Minor(uint64(st.Rdev))) != m.Device {
		return 0, errors.New("LOOP_CARRIER_DEVICE_CHANGED")
	}
	if _, e = ext4info.Read(block, math.MaxUint64, c.UUID); e != nil {
		return 0, e
	}
	return free, nil
}

// OpenParent pins the intended filesystem before walking or creating a directory.
func OpenParent(image Image, create bool) (*os.File, uint64, error) {
	c := image.Carrier
	if !IDPattern.MatchString(image.ID) || !appmount.Clean(image.Path) || !appmount.Within(image.Path, c.MountPoint) || image.Path == c.MountPoint || !strings.HasPrefix(c.MountPoint, "/mnt/") {
		return nil, 0, errors.New("LOOP_PATH_INVALID")
	}
	root, e := appmount.Open(c.MountPoint, false)
	if e != nil {
		return nil, 0, e
	}
	defer root.Close()
	free, e := ProbeCarrier(root, c)
	if e != nil {
		return nil, 0, e
	}
	relative, e := filepath.Rel(c.MountPoint, filepath.Dir(image.Path))
	if e != nil || relative == "." {
		return nil, 0, errors.New("LOOP_DIRECTORY_REQUIRED: 镜像需要独立目录")
	}
	parent, e := appmount.OpenAt(root, relative, create)
	if e != nil {
		return nil, 0, e
	}
	var st unix.Stat_t
	if e = unix.Fstat(int(parent.Fd()), &st); e != nil {
		parent.Close()
		return nil, 0, e
	}
	if image.ParentInode != 0 && image.ParentInode != st.Ino {
		parent.Close()
		return nil, 0, errors.New("LOOP_DIRECTORY_REPLACED")
	}
	location, _, e := appmount.Probe(parent)
	rootLocation, _, rootErr := appmount.Probe(root)
	if e != nil || rootErr != nil || location.ID != rootLocation.ID {
		parent.Close()
		return nil, 0, errors.New("LOOP_DIRECTORY_OVERMOUNTED")
	}
	return parent, free, nil
}
func OpenFile(parent *os.File, image Image, write bool) (*os.File, error) {
	flags := unix.O_RDONLY
	if write {
		flags = unix.O_RDWR
	}
	fd, e := unix.Openat(int(parent.Fd()), filepath.Base(image.Path), flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), image.Path)
	if _, e = Inspect(f, image); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func Inspect(f *os.File, image Image) (unix.Stat_t, error) {
	var st unix.Stat_t
	e := unix.Fstat(int(f.Fd()), &st)
	if e != nil {
		return st, e
	}
	size, e := strconv.ParseUint(image.Bytes, 10, 64)
	if e != nil || size < MinBytes || size > MaxBytes || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0022 != 0 || st.Nlink != 1 || uint64(st.Size) != size || (image.Inode != 0 && image.Inode != st.Ino) {
		return st, errors.New("LOOP_FILE_CHANGED: 镜像必须为独占、可信且大小匹配的普通文件")
	}
	if image.Inode != 0 {
		token := make([]byte, 64)
		n, e := unix.Fgetxattr(int(f.Fd()), Attribute, token)
		if e != nil || string(token[:n]) != image.ID {
			return st, errors.New("LOOP_FILE_IDENTITY_CHANGED: 镜像身份已改变")
		}
	}
	header := make([]byte, 512)
	if _, e = f.ReadAt(header, 0); e != nil {
		return st, e
	}
	tail := make([]byte, 512)
	if _, e = f.ReadAt(tail, st.Size-512); e != nil {
		return st, e
	}
	for _, magic := range [][]byte{[]byte("QFI\xfb"), []byte("KDMV"), []byte("# Disk DescriptorFile"), []byte("vhdxfile"), []byte("LUKS\xba\xbe"), {0x1f, 0x8b}, {0x50, 0x4b, 0x03, 0x04}} {
		if bytes.HasPrefix(header, magic) {
			return st, errors.New("LOOP_FORMAT_UNSUPPORTED: 首期仅支持完整未加密raw镜像")
		}
	}
	if bytes.HasPrefix(tail, []byte("conectix")) {
		return st, errors.New("LOOP_FORMAT_UNSUPPORTED: VHD待支持")
	}
	return st, nil
}
func OpenImage(image Image) (*os.File, *os.File, error) {
	p, _, e := OpenParent(image, false)
	if e != nil {
		return nil, nil, e
	}
	f, e := OpenFile(p, image, !image.ReadOnly)
	if e != nil {
		p.Close()
		return nil, nil, e
	}
	return p, f, nil
}

// VerifyLoop is read-only. A path or loop number alone never grants authority.
func VerifyLoop(name string) (Image, error) {
	st, _, e := (Store{Path: RegistryPath}).Load()
	if e != nil {
		return Image{}, e
	}
	info, e := ReadLoop(name)
	if e != nil {
		return Image{}, e
	}
	for _, image := range st.Images {
		if image.Inode == 0 || image.ParentInode == 0 {
			continue
		}
		parent, f, e := OpenImage(image)
		if e != nil {
			continue
		}
		var stat unix.Stat_t
		e = unix.Fstat(int(f.Fd()), &stat)
		f.Close()
		parent.Close()
		if e == nil && Matches(info, stat) && OptionsMatch(info, image) {
			return image, nil
		}
	}
	return Image{}, errors.New("LOOP_NOT_OWNED")
}
func boolFlag(ro bool) uint32 {
	if ro {
		return unix.LO_FLAGS_READ_ONLY
	}
	return 0
}
