// Package ownedfile installs only exact feature-owned files; custom content is never replaced.
package ownedfile

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
)

func File(path, content string, mode os.FileMode) error {
	parent, e := appmount.Open(filepath.Dir(path), false)
	if e != nil {
		return e
	}
	defer parent.Close()
	fd, e := unix.Openat(int(parent.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e == nil {
		f := os.NewFile(uintptr(fd), path)
		defer f.Close()
		info, e := f.Stat()
		if e != nil {
			return e
		}
		var stat unix.Stat_t
		if e = unix.Fstat(fd, &stat); e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != mode || stat.Uid != uint32(os.Geteuid()) {
			return errors.New("文件权限或归属已改变")
		}
		raw, e := io.ReadAll(io.LimitReader(f, int64(len(content)+1)))
		if e != nil {
			return e
		}
		if string(raw) != content {
			return errors.New("已有其他内容，未覆盖")
		}
		return nil
	}
	if !errors.Is(e, unix.ENOENT) {
		return e
	}
	fd, e = unix.Openat(int(parent.Fd()), filepath.Base(path), unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, uint32(mode))
	if e != nil {
		return e
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	if _, e = f.WriteString(content); e != nil {
		return e
	}
	if e = f.Chmod(mode); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	return parent.Sync()
}
