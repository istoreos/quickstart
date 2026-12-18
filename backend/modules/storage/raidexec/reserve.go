package raidexec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

// mdadm 4.3 on devtmpfs can race its own new_array uevent: lstat reports no
// node, then mknod gets EEXIST. Reserve the empty kernel slot and wait for its
// actual node before the single native create invocation. No member command
// is retried and no public node is removed on failure.
func reserveMD(ctx context.Context, path string) error {
	if !newMDPath.MatchString(path) {
		return errors.New("RAID_NEW_PATH_INVALID")
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(path, "/dev/md"), 10, 32)
	if err != nil || number >= 256 {
		return errors.New("RAID_NEW_INDEX_UNSUPPORTED")
	}
	return lease.Run(ctx, "准备本次新阵列内核位置", func() error {
		for _, entry := range []string{path, filepath.Join("/sys/class/block", filepath.Base(path))} {
			if _, err := os.Lstat(entry); !os.IsNotExist(err) {
				return errors.New("RAID_NEW_PATH_OCCUPIED")
			}
		}
		fd, err := unix.Open("/sys/module/md_mod/parameters/new_array", unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		file := os.NewFile(uintptr(fd), "md-new-array")
		name := filepath.Base(path)
		n, writeErr := file.WriteString(name)
		closeErr := file.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n != len(name) {
			return errors.New("RAID_NEW_KERNEL_SLOT_INCOMPLETE")
		}
		deadline := time.Now().Add(8 * time.Second)
		for {
			var stat unix.Stat_t
			if err = unix.Lstat(path, &stat); err == nil {
				if stat.Mode&unix.S_IFMT != unix.S_IFBLK || unix.Major(uint64(stat.Rdev)) != 9 || unix.Minor(uint64(stat.Rdev)) != uint32(number) {
					return errors.New("RAID_NEW_KERNEL_NODE_CHANGED")
				}
				base := filepath.Join("/sys/dev/block", "9:"+strconv.FormatUint(number, 10))
				state, stateErr := os.ReadFile(filepath.Join(base, "md/array_state"))
				size, sizeErr := os.ReadFile(filepath.Join(base, "size"))
				slaves, slavesErr := os.ReadDir(filepath.Join(base, "slaves"))
				if stateErr == nil && sizeErr == nil && slavesErr == nil && strings.TrimSpace(string(state)) == "clear" && strings.TrimSpace(string(size)) == "0" && len(slaves) == 0 {
					return nil
				}
				return errors.New("RAID_NEW_KERNEL_SLOT_NOT_EMPTY")
			} else if !os.IsNotExist(err) {
				return err
			}
			if time.Now().After(deadline) {
				return errors.New("RAID_NEW_KERNEL_NODE_TIMEOUT")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
	})
}

// ReserveMD is shared by selected-UUID assembly and the existing create flow.
// It reserves only a new, verified-empty kernel slot under the storage lease.
func ReserveMD(ctx context.Context, path string) error {
	if !lease.Held(ctx) {
		return errors.New("RAID_RESERVATION_LEASE_REQUIRED")
	}
	return reserveMD(ctx, path)
}
