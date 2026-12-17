package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

// WithHostLease serializes an owning service's startup mount with storage
// tasks. The caller must validate its durable ownership/UUID registration;
// this does not sign a UI request, replay a task or permit arbitrary commands.
func (m *Manager) WithHostLease(ctx context.Context, run func(context.Context) error) error {
	lock, err := m.lock()
	if err != nil {
		return err
	}
	defer unlock(lock)
	return run(lease.WithLock(ctx, lock))
}

// WithInheritedHostLease is the independent guard's fixed FD3 entry. It checks
// the same canonical journal lock inode and retains its inherited open-file
// description. Never LOCK_UN it: a surviving parent still owns that same lock.
func (m *Manager) WithInheritedHostLease(ctx context.Context, run func(context.Context) error) error {
	parent, err := appmount.Open(m.dir, false)
	if err != nil {
		return err
	}
	defer parent.Close()
	fd, err := unix.Openat(int(parent.Fd()), "writer.lock", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var pinned, canonical unix.Stat_t
	if unix.Fstat(3, &pinned) != nil || unix.Fstat(fd, &canonical) != nil || pinned.Mode&unix.S_IFMT != unix.S_IFREG || pinned.Uid != uint32(os.Geteuid()) || pinned.Mode&0077 != 0 || pinned.Nlink != 1 || pinned.Dev != canonical.Dev || pinned.Ino != canonical.Ino {
		return errors.New("STORAGE_INHERITED_LEASE_CHANGED")
	}
	if err = unix.Flock(3, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return ErrBusy
	}
	f := os.NewFile(3, filepath.Join(m.dir, "writer.lock"))
	defer f.Close()
	return run(lease.WithLock(ctx, f))
}
