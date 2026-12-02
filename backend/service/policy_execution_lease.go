package service

import (
	"errors"
	"os"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// Protocol 1: every policy executor on a device holds this same flock for its
// entire admitted-work lifetime. Never unlink/replace the lock file. A PID or
// marker is not ownership. Old binaries without this protocol cannot hand over.
const DefaultPolicyExecutionLeasePath = "/var/lock/quickstart-policy-executor.lock"

var ErrPolicyExecutorBusy = errors.New("another policy executor holds the device lease")

type PolicyExecutionLease struct {
	mu   sync.Mutex
	file *os.File
}

func AcquirePolicyExecutionLease(path string) (*PolicyExecutionLease, error) {
	if path == "" {
		return nil, errors.New("policy execution lease path is required")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("policy execution lease is not a regular file")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || info.Mode().Perm()&0077 != 0 {
		file.Close()
		return nil, errors.New("policy execution lease must be private and owned by this executor user")
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, ErrPolicyExecutorBusy
		}
		return nil, err
	}
	observed, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, observed) {
		file.Close()
		return nil, errors.New("policy execution lease path changed during acquisition")
	}
	return &PolicyExecutionLease{file: file}, nil
}

// Release is the last step after ALL request/policy/notification work actually
// ended and final checkpoints succeeded. Callers retain this object on timeout.
func (lease *PolicyExecutionLease) Release() error {
	if lease == nil {
		return nil
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.file == nil {
		return nil
	}
	// All actual work has joined before this call. Explicit unlock also covers
	// short-lived fork/exec copies; CLOEXEC alone cannot release those before exec.
	if err := unix.Flock(int(lease.file.Fd()), unix.LOCK_UN); err != nil {
		return err
	}
	err := lease.file.Close()
	lease.file = nil
	return err
}
