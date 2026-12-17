// Package appmount binds an application directory to a real, writable EXT4
// mount. A directory with the right name is never evidence of a mounted disk.
package appmount

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type Mount struct {
	Target  string `json:"target"`
	Root    string `json:"root"`
	Device  string `json:"device"`
	ID      uint64 `json:"-"`
	Options string `json:"-"`
}

func Clean(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/" && len(path) <= 4096 && !strings.ContainsAny(path, "\x00\r\n")
}
func Within(path, parent string) bool {
	return path == parent || strings.HasPrefix(path, strings.TrimRight(parent, "/")+"/")
}

// Open walks without following symlinks. Every path component must remain
// under host administration; the final FD also pins the filesystem for I/O.
func Open(path string, create bool) (*os.File, error) {
	if !Clean(path) {
		return nil, errors.New("APP_PATH_INVALID")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return walk(fd, strings.Split(strings.TrimPrefix(path, "/"), "/"), create, path)
}

// OpenAt creates only inside the already verified filesystem directory. A
// rename or overmount of its former pathname cannot redirect the creation.
func OpenAt(parent *os.File, relative string, create bool) (*os.File, error) {
	if relative == "" || filepath.IsAbs(relative) || filepath.Clean(relative) != relative || relative == "." || relative == ".." || strings.HasPrefix(relative, "../") || strings.ContainsAny(relative, "\x00\r\n") {
		return nil, errors.New("APP_RELATIVE_PATH_INVALID")
	}
	fd, err := unix.Openat(int(parent.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return walk(fd, strings.Split(relative, "/"), create, filepath.Join(parent.Name(), relative))
}
func walk(fd int, parts []string, create bool, path string) (*os.File, error) {
	for _, part := range parts {

		child, e := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e == unix.ENOENT && create {
			if e = unix.Mkdirat(fd, part, 0700); e == nil {
				child, e = unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			}
		}
		if e != nil {
			unix.Close(fd)
			return nil, e
		}
		var st unix.Stat_t
		e = unix.Fstat(child, &st)
		sticky := st.Uid == 0 && st.Mode&unix.S_ISVTX != 0
		if e != nil || st.Uid != uint32(os.Geteuid()) && st.Uid != 0 || st.Mode&0022 != 0 && !sticky {
			unix.Close(child)
			unix.Close(fd)
			return nil, fmt.Errorf("APP_PATH_UNTRUSTED: %s (uid=%d mode=%o)", part, st.Uid, st.Mode)
		}
		unix.Close(fd)
		fd = child
	}
	return os.NewFile(uintptr(fd), path), nil
}

// Location selects the actual kernel mount ID, including bind mounts and
// overmounts. It also lets startup reject an occupied wrong mountpoint.
func Location(file *os.File) (Mount, error) {
	var result Mount
	var st unix.Statx_t
	if err := unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st); err != nil {
		return result, err
	}
	if st.Mask&unix.STATX_MNT_ID == 0 {
		return result, errors.New("APP_MOUNT_ID_UNSUPPORTED: 内核未提供可核实的挂载实例ID")
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return result, err
	}
	decode := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		id, e := strconv.ParseUint(f[0], 10, 64)
		if e != nil || id != st.Mnt_id {
			continue
		}
		sep := -1
		for i, v := range f {
			if v == "-" {
				sep = i
				break
			}
		}
		if sep < 6 || len(f) < sep+4 {
			return result, errors.New("APP_MOUNT_UNKNOWN")
		}
		return Mount{Target: decode(f[4]), Root: decode(f[3]), Device: f[2], ID: id, Options: f[5]}, nil
	}
	return result, fmt.Errorf("APP_MOUNT_MISSING: %d", st.Mnt_id)
}
func Probe(file *os.File) (Mount, uint64, error) {
	result, err := Location(file)
	if err != nil {
		return result, 0, err
	}
	var fs unix.Statfs_t
	if err = unix.Fstatfs(int(file.Fd()), &fs); err != nil {
		return result, 0, err
	}
	if fs.Type != unix.EXT4_SUPER_MAGIC || fs.Flags&unix.ST_RDONLY != 0 || !strings.Contains(","+result.Options+",", ",rw,") {
		return result, 0, errors.New("APP_MOUNT_NOT_WRITABLE_EXT4")
	}
	if result.Target == "/" || result.Target == "/rom" {
		return result, 0, errors.New("APP_MOUNT_OVERLAY_FALLBACK")
	}
	if fs.Bsize <= 0 || fs.Bavail > ^uint64(0)/uint64(fs.Bsize) {
		return result, 0, errors.New("APP_CAPACITY_UNKNOWN")
	}
	return result, fs.Bavail * uint64(fs.Bsize), nil
}
