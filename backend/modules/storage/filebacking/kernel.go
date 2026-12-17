package filebacking

import (
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

var loopName = regexp.MustCompile(`^loop[0-9]+$`)

func openLoop(name string, write, create bool) (*os.File, error) {
	if !loopName.MatchString(name) {
		return nil, errors.New("LOOP_DEVICE_INVALID")
	}
	number, e := strconv.ParseUint(name[4:], 10, 20)
	if e != nil {
		return nil, e
	}
	path := "/dev/" + name
	if create {
		if e = unix.Mknod(path, unix.S_IFBLK|0600, int(unix.Mkdev(7, uint32(number)))); e != nil && e != unix.EEXIST {
			return nil, e
		}
	}
	flags := unix.O_RDONLY
	if write {
		flags = unix.O_RDWR
	}
	fd, e := unix.Open(path, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	var st unix.Stat_t
	if e = unix.Fstat(fd, &st); e != nil || st.Mode&unix.S_IFMT != unix.S_IFBLK || uint64(st.Rdev) != unix.Mkdev(7, uint32(number)) {
		f.Close()
		return nil, errors.New("LOOP_DEVICE_REPLACED")
	}
	return f, nil
}
func ReadLoop(name string) (*unix.LoopInfo64, error) {
	f, e := openLoop(name, false, false)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return unix.IoctlLoopGetStatus64(int(f.Fd()))
}
func Matches(info *unix.LoopInfo64, st unix.Stat_t) bool {
	return info.Device == uint64(st.Dev) && info.Inode == st.Ino && info.Offset == 0 && info.Sizelimit == 0 && info.Encrypt_type == 0
}
func OptionsMatch(info *unix.LoopInfo64, image Image) bool {
	return info.Flags&(unix.LO_FLAGS_READ_ONLY|unix.LO_FLAGS_PARTSCAN|unix.LO_FLAGS_AUTOCLEAR) == unix.LO_FLAGS_PARTSCAN|boolFlag(image.ReadOnly)
}
func Mappings(f *os.File) ([]string, error) {
	var stat unix.Stat_t
	if e := unix.Fstat(int(f.Fd()), &stat); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir("/sys/class/block")
	if e != nil {
		return nil, e
	}
	out := []string{}
	for _, entry := range entries {
		if !loopName.MatchString(entry.Name()) {
			continue
		}
		info, e := ReadLoop(entry.Name())
		if errors.Is(e, unix.ENXIO) {
			continue
		}
		if e != nil {
			// Missing device nodes must not turn a possible active mapping into "unused".
			backing, readErr := os.ReadFile(filepath.Join("/sys/class/block", entry.Name(), "loop/backing_file"))
			if readErr == nil && len(backing) > 0 {
				return nil, errors.New("LOOP_BINDINGS_UNKNOWN: 有未能核实的内核关联")
			}
			continue
		}
		if info.Device == uint64(stat.Dev) && info.Inode == stat.Ino {
			if !Matches(info, stat) {
				return nil, errors.New("LOOP_PARTIAL_BINDING: 已存在部分范围关联")
			}
			out = append(out, "/dev/"+entry.Name())
		}
	}
	return out, nil
}
func Attach(f *os.File, image Image) (string, error) {
	mappings, e := Mappings(f)
	if e != nil {
		return "", e
	}
	if len(mappings) > 0 {
		return "", errors.New("LOOP_ALREADY_ASSOCIATED: 镜像已有设备关联")
	}
	control, e := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
	if e != nil {
		return "", e
	}
	defer control.Close()
	for attempt := 0; attempt < 8; attempt++ {
		number, e := unix.IoctlRetInt(int(control.Fd()), unix.LOOP_CTL_GET_FREE)
		if e != nil {
			return "", e
		}
		name := fmt.Sprintf("loop%d", number)
		device, e := openLoop(name, true, true)
		if e != nil {
			return "", e
		}
		config := unix.LoopConfig{Fd: uint32(f.Fd()), Size: 512, Info: unix.LoopInfo64{Flags: unix.LO_FLAGS_PARTSCAN | boolFlag(image.ReadOnly)}}
		copy(config.Info.File_name[:], "quickstart:"+image.ID)
		e = unix.IoctlLoopConfigure(int(device.Fd()), &config)
		if e == unix.EBUSY {
			device.Close()
			continue
		}
		if e != nil {
			device.Close()
			return "", e
		}
		info, e := unix.IoctlLoopGetStatus64(int(device.Fd()))
		var stat unix.Stat_t
		statErr := unix.Fstat(int(f.Fd()), &stat)
		device.Close()
		if e != nil || statErr != nil || !Matches(info, stat) || !OptionsMatch(info, image) {
			return "", errors.New("LOOP_ATTACH_UNVERIFIED")
		}
		return "/dev/" + name, nil
	}
	return "", errors.New("LOOP_ALLOCATION_BUSY")
}
func Detach(path string, f *os.File) error {
	// LOOP_CLR_FD operates on the association; opening read-only also supports
	// read-only images. The kernel checks the ioctl independently of data writes.
	device, e := openLoop(filepath.Base(path), false, false)
	if e != nil {
		return e
	}
	defer device.Close()
	info, e := unix.IoctlLoopGetStatus64(int(device.Fd()))
	if e != nil {
		return e
	}
	var st unix.Stat_t
	if e = unix.Fstat(int(f.Fd()), &st); e != nil {
		return e
	}
	if !Matches(info, st) {
		return errors.New("LOOP_BINDING_CHANGED")
	}
	return unix.IoctlSetInt(int(device.Fd()), unix.LOOP_CLR_FD, 0)
}
