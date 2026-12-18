// Package labsource recognizes explicitly enrolled, root-owned file-backed test
// disks. Unregistered loops remain unreliable and can never qualify by /dev name.
package labsource

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const BaseDir = "/etc/quickstart/storage/test-disks"
const Registry = "/etc/quickstart/storage/test-disks.json"
const attribute = "user.quickstart.test-disk-id"

type Record struct {
	Nonce  string `json:"nonce"`
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	Bytes  int64  `json:"bytes"`
}

func fileInfo(path, base string, uid uint32) (os.FileInfo, *syscall.Stat_t, error) {
	clean := filepath.Clean(path)
	if !strings.HasPrefix(clean, filepath.Clean(base)+"/") {
		return nil, nil, errors.New("test disk outside dedicated directory")
	}
	for current := clean; current != "/"; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return nil, nil, err
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		insideBase := current == filepath.Clean(base) || strings.HasPrefix(current, filepath.Clean(base)+"/")
		trustedOwner := ok && (stat.Uid == uid || (!insideBase && stat.Uid == 0))
		stickyAncestor := ok && !insideBase && stat.Uid == 0 && info.Mode()&os.ModeSticky != 0
		if !trustedOwner || info.Mode()&os.ModeSymlink != 0 || (info.Mode().Perm()&0022 != 0 && !stickyAncestor) {
			return nil, nil, errors.New("test source path must be trusted and not writable by others")
		}
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return nil, nil, err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || stat.Nlink != 1 || info.Size() < 32*1024*1024 {
		return nil, nil, errors.New("test disk must be an exclusive regular file of at least 32 MiB")
	}
	return info, stat, nil
}

// Enroll is used only by the task's local test tool, never from an HTTP route.
// It refuses preexisting enrollment and writes no block device or filesystem.
func Enroll(path string) error {
	if os.Geteuid() != 0 {
		return errors.New("test disk enrollment requires root")
	}
	info, stat, err := fileInfo(path, BaseDir, 0)
	if err != nil {
		return err
	}
	records := map[string]Record{}
	raw, err := os.ReadFile(Registry)
	if err == nil {
		if err = json.Unmarshal(raw, &records); err != nil || records == nil {
			return errors.New("invalid test disk registry")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, exists := records[path]; exists {
		return errors.New("disk already enrolled")
	}
	// Keep previous milestone fixtures enrolled for reboot/regression evidence.
	// This root-only lab registry limit is independent of the 32-target write
	// guard limit; it does not grant additional HTTP or physical-disk authority.
	if len(records) >= 64 {
		return errors.New("test disk registry limit")
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(nonce[:])
	if err = syscall.Setxattr(path, attribute, []byte(token), 1); err != nil {
		return fmt.Errorf("test disk xattr: %w", err)
	}
	records[path] = Record{token, uint64(stat.Dev), stat.Ino, info.Size()}
	raw, err = json.Marshal(records)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(Registry), ".test-disks-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), Registry); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(Registry))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func Verify(kernelName string) (string, error) {
	if !strings.HasPrefix(kernelName, "loop") || strings.ContainsAny(kernelName, "/\\\x00") {
		return "", errors.New("not a loop device")
	}
	base := "/sys/class/block/" + kernelName + "/loop/"
	backing, err := os.ReadFile(base + "backing_file")
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(string(backing))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	for _, name := range []string{"offset", "sizelimit"} {
		value, err := os.ReadFile(base + name)
		if err != nil || strings.TrimSpace(string(value)) != "0" {
			return "", errors.New("only complete test image bindings are enrolled")
		}
	}
	return verifyFile(path, Registry, BaseDir, 0)
}

// VerifyImage permits the local lab tool to reattach only an already enrolled
// image after reboot. It does not enroll, resize or modify an image.
func VerifyImage(path string) (string, error) {
	return verifyFile(path, Registry, BaseDir, 0)
}
func verifyFile(path, registry, base string, uid uint32) (string, error) {
	info, stat, err := fileInfo(path, base, uid)
	if err != nil {
		return "", err
	}
	registryInfo, err := os.Lstat(registry)
	if err != nil {
		return "", err
	}
	owner, ok := registryInfo.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uid || !registryInfo.Mode().IsRegular() || registryInfo.Mode().Perm()&0077 != 0 || registryInfo.Size() > 64*1024 {
		return "", errors.New("untrusted test disk registry")
	}
	raw, err := os.ReadFile(registry)
	if err != nil {
		return "", err
	}
	var records map[string]Record
	if json.Unmarshal(raw, &records) != nil || records == nil {
		return "", errors.New("invalid registry")
	}
	record, ok := records[path]
	if !ok || record.Device != uint64(stat.Dev) || record.Inode != stat.Ino || record.Bytes != info.Size() || len(record.Nonce) != 32 {
		return "", errors.New("test source file changed")
	}
	value := make([]byte, 128)
	n, err := syscall.Getxattr(path, attribute, value)
	if err != nil || string(value[:n]) != record.Nonce {
		return "", errors.New("test source identity changed")
	}
	return "test-image:" + record.Nonce, nil
}
