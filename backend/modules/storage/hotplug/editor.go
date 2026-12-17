package hotplug

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const EditorLockPath = "/var/lock/quickstart-storage-editor.lock"

// The same inode carries a flock and the bounded affected-name set. A crashed
// worker cannot leave a permanent suppression marker: only a held lock counts.
func BeginEditor(names []string) (*os.File, error) { return beginEditor(EditorLockPath, names) }
func beginEditor(path string, names []string) (*os.File, error) {
	if len(names) == 0 || len(names) > 256 {
		return nil, errors.New("EDITOR_HOTPLUG_NAMES_INVALID")
	}
	for _, name := range names {
		if !kernelBlockName.MatchString(name) {
			return nil, errors.New("EDITOR_HOTPLUG_NAMES_INVALID")
		}
	}
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 || st.Nlink != 1 {
		return nil, errors.New("EDITOR_HOTPLUG_LOCK_UNTRUSTED")
	}
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(names)
	if err = f.Truncate(0); err != nil {
		return nil, err
	}
	if _, err = f.WriteAt(raw, 0); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	ok = true
	return f, nil
}

func EditorSuppressed(device string) (bool, error) { return editorSuppressed(EditorLockPath, device) }
func editorSuppressed(path, device string) (bool, error) {
	if !kernelBlockName.MatchString(device) {
		return true, errors.New("invalid kernel block name")
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	f := os.NewFile(uintptr(fd), filepath.Base(path))
	defer f.Close()
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		return true, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 || st.Nlink != 1 {
		return true, errors.New("editor hotplug lock untrusted")
	}
	if err = unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB); err == nil {
		return false, nil
	}
	if err != unix.EWOULDBLOCK && err != unix.EAGAIN {
		return true, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 32*1024))
	if err != nil {
		return true, err
	}
	var names []string
	if json.Unmarshal(raw, &names) != nil || len(names) > 256 {
		return true, errors.New("editor hotplug scope unavailable")
	}
	for _, name := range names {
		if name == device {
			return true, nil
		}
	}
	return false, nil
}
