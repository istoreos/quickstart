package hotplug

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Persistent projections are available before Quickstart starts. The two
// owners publish separately, so one owner's write never erases the other.
const SystemVGListPath = "/etc/quickstart/storage/hotplug-owned-vgs.system.list"
const HostAppVGListPath = "/etc/quickstart/storage/hotplug-owned-vgs.hostapp.list"

func compactOwnedVGs(uuids []string) ([]string, error) {
	seen := make(map[string]bool, len(uuids))
	for _, uuid := range uuids {
		compact := strings.ReplaceAll(uuid, "-", "")
		if !compactLVMID.MatchString(compact) {
			return nil, errors.New("HOTPLUG_VG_UUID_INVALID")
		}
		seen[compact] = true
	}
	out := make([]string, 0, len(seen))
	for uuid := range seen {
		out = append(out, uuid)
	}
	sort.Strings(out)
	return out, nil
}

// ReadOwnedVGList reads the firmware projection without treating an invalid
// list as empty. A missing file and an explicitly empty list remain distinct.
func ReadOwnedVGList(path string) ([]string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
		return nil, errors.New("HOTPLUG_VG_FILE_UNTRUSTED")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) > 4096 {
		return nil, errors.New("HOTPLUG_VG_FILE_UNTRUSTED")
	}
	if len(raw) == 0 {
		return []string{}, nil
	}
	if raw[len(raw)-1] != '\n' {
		return nil, errors.New("HOTPLUG_VG_LIST_INVALID")
	}
	ids := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	for _, id := range ids {
		if !compactLVMID.MatchString(id) {
			return nil, errors.New("HOTPLUG_VG_LIST_INVALID")
		}
	}
	return ids, nil
}

// Stage keeps both old and new valid owners protected until the durable
// registry rename. An invalid old ID must not prevent removal of that record.
func StageOwnedVGList(path string, old, next []string) error {
	if _, err := compactOwnedVGs(next); err != nil {
		return err
	}
	union := append([]string{}, next...)
	for _, uuid := range old {
		if _, err := compactOwnedVGs([]string{uuid}); err == nil {
			union = append(union, uuid)
		}
	}
	return PublishOwnedVGList(path, union)
}

func PublishOwnedVGList(path string, uuids []string) error {
	ids, err := compactOwnedVGs(uuids)
	if err != nil {
		return err
	}
	dirName := filepath.Dir(path)
	var stat unix.Stat_t
	if err = unix.Lstat(dirName, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0022 != 0 {
		return errors.New("HOTPLUG_VG_DIR_UNTRUSTED")
	}
	content := ""
	if len(ids) != 0 {
		content = strings.Join(ids, "\n") + "\n"
	}
	if info, statErr := os.Lstat(path); statErr == nil {
		owner, ok := info.Sys().(*syscall.Stat_t)
		if !ok || owner.Uid != uint32(os.Geteuid()) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return errors.New("HOTPLUG_VG_FILE_UNTRUSTED")
		}
		existing, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if string(existing) == content {
			return nil
		}
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	f, err := os.CreateTemp(dirName, ".hotplug-owned-vgs-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.WriteString(content)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(dirName)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
