// Package lease passes a storage write lock through command execution.
package lease

import (
	"context"
	"os"
	"os/exec"
)

type key struct{}

func WithLock(ctx context.Context, file *os.File) context.Context {
	return context.WithValue(ctx, key{}, file)
}

// Held lets an owning use case reuse its admitted task lease for a startup
// mount instead of attempting to acquire the same flock a second time.
func Held(ctx context.Context) bool {
	file, ok := ctx.Value(key{}).(*os.File)
	return ok && file != nil && file.Fd() != ^uintptr(0)
}

// ExtraFiles gives the child its own non-CLOEXEC descriptor for the same flock.
// If the worker process dies, the lock remains held while its command survives.
// Ordinary HTTP/request contexts carry no lease and remain unchanged.
func Attach(ctx context.Context, command *exec.Cmd) {
	if file, ok := ctx.Value(key{}).(*os.File); ok {
		command.ExtraFiles = append(command.ExtraFiles, file)
	}
	if file, ok := ctx.Value(auxLockKey{}).(*os.File); ok {
		command.ExtraFiles = append(command.ExtraFiles, file)
	}
}

type auxLockKey struct{}

// Keep editor hotplug suppression alive if a surviving write child outlives
// its worker, just as for the host write lease.
func WithAuxLock(ctx context.Context, file *os.File) context.Context {
	return context.WithValue(ctx, auxLockKey{}, file)
}

type observerKey struct{}
type Observer func(string, func() error) error

func WithObserver(ctx context.Context, observe Observer) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

// ForCleanup keeps resource leases while selecting the owning cleanup journal.
// It does not clear cancellation or authorise a resource; the owner must still
// verify its durable lease/UUID record before releasing it.
func ForCleanup(ctx context.Context) context.Context {
	if observer, ok := ctx.Value(cleanupObserverKey{}).(Observer); ok {
		return WithObserver(ctx, observer)
	}
	return ctx
}

type cleanupObserverKey struct{}

func WithCleanupObserver(ctx context.Context, observer Observer) context.Context {
	return context.WithValue(ctx, cleanupObserverKey{}, observer)
}
func Run(ctx context.Context, name string, run func() error) error {
	if observe, ok := ctx.Value(observerKey{}).(Observer); ok {
		return observe(name, run)
	}
	return run()
}

type raidMemberKey struct{}

// A signed preflight selected the existing-RAID-partition branch. The provider
// must not fall back to erasing the whole disk if its later read disagrees.
func WithExistingRaidMember(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, raidMemberKey{}, path)
}
func ExistingRaidMember(ctx context.Context) (string, bool) {
	path, ok := ctx.Value(raidMemberKey{}).(string)
	return path, ok
}

type taskKey struct{}

func WithTaskID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, taskKey{}, id)
}
func TaskID(ctx context.Context) string { id, _ := ctx.Value(taskKey{}).(string); return id }
