package sandboxapp

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

func verifyForPreparation(ctx context.Context, info ext4info.Info, allowFormat bool, replay, verify func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if info.State&2 != 0 {
		return errors.New("SANDBOX_FILESYSTEM_REPAIR_REQUIRED: 文件系统记录错误；不自动修复")
	}
	if info.JournalNeedsRecovery {
		if allowFormat || !info.Checksum || !info.InternalJournal {
			return errors.New("SANDBOX_JOURNAL_UNVERIFIED: 已有内部日志与文件系统身份未核实，保留原卷")
		}
		if err := replay(ctx); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return verify(ctx)
}

// A normal EXT4 mount may replay its existing journal. Only an admitted owner
// of the exact registered LV/FS may use this path; it never calls fsck repair,
// changes the marker or prepares upper/work. A separate read-only check follows.
func (n Native) replayJournal(ctx context.Context, root ownership.SandboxRoot, check func(context.Context) error) (result error) {
	if !lease.Held(ctx) || lease.TaskID(ctx) != root.TaskID {
		return errors.New("SANDBOX_ADMITTED_TASK_REQUIRED")
	}
	if err := check(ctx); err != nil {
		return err
	}
	facts, binding, err := n.initializationProof(ctx, root)
	if err != nil {
		return err
	}
	if err = initializationScope(facts, root); err != nil {
		return err
	}
	if len(facts.Filesystem.Mounts) != 0 {
		return errors.New("SANDBOX_JOURNAL_OFFLINE_REQUIRED")
	}
	dir, err := appmount.Open(prepareMount, true)
	if err != nil {
		return err
	}
	err = (ext4.System{}).MountFilesystemAt(ctx, facts.Origin, dir, binding)
	dir.Close()
	if err != nil {
		return err
	}
	mounted := true
	defer func() {
		if mounted {
			result = errors.Join(result, unmountPreparation(lease.ForCleanup(ctx), binding.MajorMinor))
		}
	}()
	dir, err = appmount.Open(prepareMount, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	location, _, err := appmount.Probe(dir)
	if err != nil {
		return err
	}
	if location.Target != prepareMount || location.Root != "/" || location.Device != binding.MajorMinor {
		return errors.New("SANDBOX_JOURNAL_MOUNT_CHANGED")
	}
	if err = sandboxboot.CheckMarker(prepareMount, root); err != nil {
		return err
	}
	if err = unix.Syncfs(int(dir.Fd())); err != nil {
		return err
	}
	dir.Close()
	if err = unmountPreparation(ctx, binding.MajorMinor); err != nil {
		return err
	}
	mounted = false
	return check(ctx)
}
