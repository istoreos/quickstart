package sandboxapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// A historical successful enable task is immutable. A later kernel can boot
// into the base filesystem without using that sandbox; only its current
// association changes after fresh evidence under the same host write lease.
func (n Service) reconcileLaterBoot(ctx context.Context, root ownership.SandboxRoot) error {
	if root.Phase != "active" && root.Phase != "boot-failed" {
		return nil
	}
	f := n.Files
	if f == nil {
		f = inventory.SystemHost{}
	}
	rawBoot, err := f.ReadFile("/proc/sys/kernel/random/boot_id")
	boot := strings.TrimSpace(string(rawBoot))
	if err != nil || !bootID.MatchString(boot) {
		return errors.New("SANDBOX_BOOT_ID_UNKNOWN")
	}
	// Normal boots are acknowledged by the immutable ROM verifier. Avoid a
	// forced inventory collection and write lease on every background tick.
	if boot == root.ObservedBootID || boot == root.BeforeBootID {
		return nil
	}
	return n.Tasks.WithHostLease(ctx, func(ctx context.Context) error {
		current, raw, err := n.Roots.Load()
		if err != nil {
			return err
		}
		if current == nil || current.TaskID != root.TaskID || current.Phase != "active" && current.Phase != "boot-failed" {
			return nil
		}
		task, err := n.Tasks.Peek(current.TaskID)
		if err != nil {
			return err
		}
		if task.State != "succeeded" {
			return nil
		}
		if err = acceptedRoot(task.Plan, *current); err != nil {
			return err
		}
		actual, actualBoot, err := n.current(n.Reader.Snapshot(ctx, true))
		if err != nil {
			return err
		}
		if actualBoot != boot || actualBoot == current.ObservedBootID || actualBoot == current.BeforeBootID {
			return nil
		}
		if actual.Kind != "base" || actual.UUID != current.BaseUUID {
			return nil
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		current.Phase = "boot-failed"
		current.ObservedBootID = actualBoot
		current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		_, err = n.Roots.Save(*current, raw)
		return err
	})
}
