// Package blockprobe coordinates this service's read-only block probes with
// process occupancy checks and verified block mutation boundaries. It never
// exempts a PID, executable or device from checking or authorizes a mutation;
// the storage lease and write guards remain independent and mandatory.
package blockprobe

import (
	"context"
	"golang.org/x/sync/semaphore"
)

const capacity int64 = 1 << 20

var window = semaphore.NewWeighted(capacity)

// Read must cover the complete descriptor/child lifetime; defer its release.
func Read(ctx context.Context) (func(), error) { return acquire(ctx, 1) }

// Idle drains existing probes and prevents new ones until the caller releases
// it. Complete all prerequisite probes before acquiring this barrier; do not
// call Read while holding it. This is local to this process, not a host lease.
// Callers still inspect every process, including external read-only programs.
func Idle(ctx context.Context) (func(), error) { return acquire(ctx, capacity) }

func acquire(ctx context.Context, n int64) (func(), error) {
	if err := window.Acquire(ctx, n); err != nil {
		return nil, err
	}
	return func() { window.Release(n) }, nil
}
