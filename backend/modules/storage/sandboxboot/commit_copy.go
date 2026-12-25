package sandboxboot

import (
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
)

func commitOpen(parent *os.File, name string) (*os.File, error) {
	fd, e := unix.Openat(int(parent.Fd()), nameOrDot(name), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(fd), "commit-directory"), nil
}
func commitAncestor(a, b *os.File) (bool, error) {
	var target unix.Stat_t
	if unix.Fstat(int(a.Fd()), &target) != nil {
		return false, commitError()
	}
	current, e := commitOpen(b, "")
	if e != nil {
		return false, e
	}
	defer func() { current.Close() }()
	for i := 0; i < 128; i++ {
		var st unix.Stat_t
		if unix.Fstat(int(current.Fd()), &st) != nil {
			return false, commitError()
		}
		if target.Dev == st.Dev && target.Ino == st.Ino {
			return true, nil
		}
		parent, e := commitOpen(current, "..")
		if e != nil {
			return false, e
		}
		var up unix.Stat_t
		if unix.Fstat(int(parent.Fd()), &up) != nil {
			parent.Close()
			return false, commitError()
		}
		if up.Dev == st.Dev && up.Ino == st.Ino {
			parent.Close()
			return false, nil
		}
		current.Close()
		current = parent
	}
	return false, commitError()
}
func commitDirectorySame(a, b *commitNode) bool {
	if a.stat.Mode != b.stat.Mode || a.stat.Uid != b.stat.Uid || a.stat.Gid != b.stat.Gid || a.flags&commitSemanticFlags != b.flags&commitSemanticFlags || len(a.attrs) != len(b.attrs) {
		return false
	}
	for k, v := range a.attrs {
		if string(v) != string(b.attrs[k]) {
			return false
		}
	}
	return true
}
func commitCheckParents(base, root *commitNode) error {
	if commitProtectedParent(root.relative) && !commitDirectorySame(base, root) {
		return errors.New("ROOT_COMMIT_CONTROL_PARENT_CHANGED")
	}
	for _, r := range root.children {
		if !commitProtectedParent(r.relative) {
			continue
		}
		var b *commitNode
		for _, v := range base.children {
			if v.name == r.name {
				b = v
				break
			}
		}
		if b != nil {
			if e := commitCheckParents(b, r); e != nil {
				return e
			}
		}
	}
	return nil
}
func commitRemove(parent *os.File, name string) error {
	var st unix.Stat_t
	if e := unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); e == unix.ENOENT {
		return nil
	} else if e != nil {
		return e
	}
	pm, e := resetMountID(int(parent.Fd()), "")
	if e != nil {
		return e
	}
	cm, e := resetMountID(int(parent.Fd()), name)
	if e != nil || cm != pm {
		return commitError()
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return unix.Unlinkat(int(parent.Fd()), name, 0)
	}
	dir, e := commitOpen(parent, name)
	if e != nil {
		return e
	}
	defer dir.Close()
	for {
		names, e := dir.Readdirnames(128)
		for _, n := range names {
			if e := commitRemove(dir, n); e != nil {
				return e
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
	}
	return unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR)
}
func commitSetAttrs(parent *os.File, name string, node *commitNode, attrs map[string][]byte) error {
	kind := node.stat.Mode & unix.S_IFMT
	var st unix.Stat_t
	if unix.Fstatat(int(parent.Fd()), nameOrDot(name), &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
		return commitError()
	}
	if st.Uid != node.stat.Uid || st.Gid != node.stat.Gid {
		if e := unix.Fchownat(int(parent.Fd()), nameOrDot(name), int(node.stat.Uid), int(node.stat.Gid), unix.AT_SYMLINK_NOFOLLOW); e != nil {
			return e
		}
	}
	var file *os.File
	if kind == unix.S_IFDIR || kind == unix.S_IFREG {
		fd, e := unix.Openat(int(parent.Fd()), nameOrDot(name), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if e != nil {
			return e
		}
		file = os.NewFile(uintptr(fd), "commit-metadata")
		defer file.Close()
		if e = unix.Fchmod(fd, node.stat.Mode&07777); e != nil {
			return e
		}
	}
	existing, e := commitAttrs(int(parent.Fd()), name)
	if e != nil {
		return e
	}
	location := fmt.Sprintf("/proc/self/fd/%d/%s", parent.Fd(), nameOrDot(name))
	for key := range existing {
		if _, keep := attrs[key]; !keep {
			if file != nil {
				e = unix.Fremovexattr(int(file.Fd()), key)
			} else {
				e = unix.Lremovexattr(location, key)
			}
			if e != nil {
				return e
			}
		}
	}
	for key, value := range attrs {
		if file != nil {
			e = unix.Fsetxattr(int(file.Fd()), key, value, 0)
		} else {
			e = unix.Lsetxattr(location, key, value, 0)
		}
		if e != nil {
			return e
		}
	}
	if kind == unix.S_IFCHR {
		fd, e := unix.Openat(int(parent.Fd()), name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return e
		}
		defer unix.Close(fd)
		if e = unix.Chmod(fmt.Sprintf("/proc/self/fd/%d", fd), node.stat.Mode&07777); e != nil {
			return e
		}
	}
	if file != nil {
		flags, e := unix.IoctlGetInt(int(file.Fd()), unix.FS_IOC_GETFLAGS)
		if e != nil {
			return e
		}
		desired := (flags & ^commitSemanticFlags) | (node.flags & commitSemanticFlags)
		if flags != desired {
			if e = unix.IoctlSetPointerInt(int(file.Fd()), unix.FS_IOC_SETFLAGS, desired); e != nil {
				return e
			}
		}
	}
	return unix.UtimesNanoAt(int(parent.Fd()), nameOrDot(name), []unix.Timespec{node.stat.Atim, node.stat.Mtim}, unix.AT_SYMLINK_NOFOLLOW)
}
