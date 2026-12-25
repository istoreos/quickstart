// Package lvmguard holds LVM2's local VG flock across identity verification and
// a fixed resize command. LVM2 2.03.25 lvextend has no UUID selector.
package lvmguard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type Reporter interface {
	Output(context.Context, string, ...string) ([]byte, error)
}

func Directory(ctx context.Context, host Reporter) (string, error) {
	raw, err := host.Output(ctx, "lvmconfig", "--type", "full", "global/locking_dir", "global/use_lvmlockd", "global/locking_type")
	if err != nil {
		return "", errors.New("LVM_FILE_LOCK_UNKNOWN: 无法核对本机LVM文件锁配置")
	}
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || values[key] != "" {
			return "", errors.New("LVM_FILE_LOCK_CONFIG_INVALID")
		}
		values[key] = value
	}
	if len(values) != 3 || values["locking_type"] != "1" || values["use_lvmlockd"] != "0" {
		return "", errors.New("LVM_FILE_LOCK_UNSUPPORTED: 此扩容仅支持已验证的本机LVM文件锁，不绕过共享VG锁")
	}
	dir, err := strconv.Unquote(values["locking_dir"])
	if err != nil || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" {
		return "", errors.New("LVM_FILE_LOCK_DIRECTORY_INVALID")
	}
	return dir, nil
}

func openDirectory(path string) (int, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return -1, err
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	parts := strings.Split(strings.TrimPrefix(resolved, "/"), "/")
	for i, part := range parts {
		next, e := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if e != nil {
			return -1, e
		}
		fd = next
		var stat unix.Stat_t
		if e = unix.Fstat(fd, &stat); e != nil {
			unix.Close(fd)
			return -1, e
		}
		stickyAncestor := i < len(parts)-1 && stat.Mode&unix.S_ISVTX != 0
		if stat.Uid != 0 || stat.Mode&0022 != 0 && !stickyAncestor {
			unix.Close(fd)
			return -1, errors.New("LVM_FILE_LOCK_DIRECTORY_UNTRUSTED")
		}
	}
	return fd, nil
}
func CheckDirectory(path string) error {
	fd, err := openDirectory(path)
	if err == nil {
		unix.Close(fd)
	}
	return err
}

// Same V_<VG> name, flock(LOCK_EX), and post-lock inode check as upstream
// lib/locking/file_locking.c and lib/misc/lvm-flock.c. Waiting LVM writers use
// that inode check too, including when a preceding writer unlinks its lock.
func Acquire(directory, vg string) (*os.File, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`).MatchString(vg) {
		return nil, errors.New("LVM_FILE_LOCK_NAME_INVALID")
	}
	dir, err := openDirectory(directory)
	if err != nil {
		return nil, err
	}
	defer unix.Close(dir)
	name := "V_" + vg
	fd, err := unix.Openat(dir, name, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	accepted := false
	defer func() {
		if !accepted {
			file.Close()
		}
	}()
	var stat, path unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Nlink != 1 {
		return nil, errors.New("LVM_FILE_LOCK_UNTRUSTED")
	}
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, errors.New("LVM_VG_BUSY: 另一项LVM操作正在修改此VG")
	}
	if err = unix.Fstatat(dir, name, &path, unix.AT_SYMLINK_NOFOLLOW); err != nil || stat.Dev != path.Dev || stat.Ino != path.Ino {
		return nil, errors.New("LVM_FILE_LOCK_REPLACED")
	}
	accepted = true
	return file, nil
}
