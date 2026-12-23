package hotplug

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// SkipListPath is a transient contract with the system block hotplug scripts.
// The scripts only compare DEVNAME with complete lines; they never run Quickstart.
const SkipListPath = "/run/quickstart/storage-hotplug-skip.list"
const FenceRequestPath = "/run/quickstart/storage-hotplug-fence.request"
const FenceAckPath = "/run/quickstart/storage-hotplug-fence.ack"

func publishSkipList(path, parent string, names []string) (string, error) {
	if len(names) == 0 || len(names) > 256 {
		return "", errors.New("HOTPLUG_SKIP_NAMES_INVALID")
	}
	if !kernelBlockName.MatchString(parent) {
		return "", errors.New("HOTPLUG_SKIP_PARENT_INVALID")
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if !kernelBlockName.MatchString(name) || seen[name] {
			return "", errors.New("HOTPLUG_SKIP_NAMES_INVALID")
		}
		seen[name] = true
	}
	if !seen[parent] {
		return "", errors.New("HOTPLUG_SKIP_PARENT_INVALID")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return "", err
	}
	var stat unix.Stat_t
	if err := unix.Lstat(dir, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0022 != 0 {
		return "", errors.New("HOTPLUG_SKIP_DIR_UNTRUSTED")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(nonce[:])
	tmp, err := os.CreateTemp(dir, ".storage-hotplug-skip-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err = tmp.Chmod(0600); err != nil {
		return "", err
	}
	if _, err = tmp.WriteString("# " + token + "\n# parent=" + parent + "\n" + strings.Join(names, "\n") + "\n"); err != nil {
		return "", err
	}
	if err = tmp.Sync(); err != nil {
		return "", err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return token, nil
}

func PublishSkipList(parent string, names []string) (string, error) {
	return publishSkipList(SkipListPath, parent, names)
}

func clearSkipList(path, token string) error {
	if token == "" {
		return errors.New("HOTPLUG_SKIP_TOKEN_INVALID")
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(raw), "# "+token+"\n") {
		return nil // A newer task owns the file.
	}
	return os.Remove(path)
}

func ClearSkipList(token string) error {
	if err := settleSkipList(context.Background(), SkipListPath, FenceRequestPath, FenceAckPath, "/sys", token); err != nil {
		return err
	}
	return clearSkipList(SkipListPath, token)
}

// ReconcileSkipList waits for any surviving write child that inherited the
// editor lock. A restart must not erase its hotplug scope while it is active.
func ReconcileSkipList(ctx context.Context) {
	reconcileSkipList(ctx, SkipListPath, EditorLockPath)
}

func reconcileSkipList(ctx context.Context, listPath, lockPath string) {
	reconcileSkipListWithSettle(ctx, listPath, lockPath, func(ctx context.Context, token string) error {
		return settleSkipList(ctx, listPath, FenceRequestPath, FenceAckPath, "/sys", token)
	})
}

func reconcileSkipListWithSettle(ctx context.Context, listPath, lockPath string, settle func(context.Context, string) error) {
	raw, err := os.ReadFile(listPath)
	if err != nil {
		return
	}
	first, _, ok := strings.Cut(string(raw), "\n")
	if !ok || !strings.HasPrefix(first, "# ") {
		return
	}
	token := strings.TrimPrefix(first, "# ")
	for {
		current, err := os.ReadFile(listPath)
		if os.IsNotExist(err) || err == nil && !strings.HasPrefix(string(current), "# "+token+"\n") {
			return
		}
		if err != nil {
			return
		}
		active, err := editorActive(lockPath)
		if err == nil && !active {
			if err = settle(ctx, token); err == nil {
				_ = clearSkipList(listPath, token)
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func editorActive(path string) (bool, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer unix.Close(fd)
	if err = unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB); err == nil {
		_ = unix.Flock(fd, unix.LOCK_UN)
		return false, nil
	}
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return true, nil
	}
	return false, err
}
