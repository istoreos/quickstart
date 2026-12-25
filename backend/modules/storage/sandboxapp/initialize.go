package sandboxapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"golang.org/x/sys/unix"
)

const prepareMount = "/tmp/quickstart-sandbox-prepare"

// Initialize consumes the existing generic LV. It never creates an LV, writes
// ordinary fstab entries, copies the live root or requests a reboot. The owning
// workflow must already have saved its exact association under the task lease.
func (n Native) Initialize(ctx context.Context, root ownership.SandboxRoot, allowFormat bool, check func(context.Context) error) (result error) {
	if !lease.Held(ctx) || lease.TaskID(ctx) != root.TaskID || check == nil {
		return errors.New("SANDBOX_ADMITTED_TASK_REQUIRED")
	}
	if err := root.Validate(); err != nil {
		return err
	}
	if err := check(ctx); err != nil {
		return err
	}
	facts, err := lvm.InspectRegisteredVolume(n.Reader.Snapshot(ctx, true), root.Pool, root.Volume)
	if err != nil {
		return err
	}
	if err = initializationScope(facts, root); err != nil {
		return err
	}
	if len(facts.Filesystem.Mounts) > 0 {
		if len(facts.Filesystem.Mounts) != 1 || facts.Filesystem.Mounts[0] != prepareMount {
			return errors.New("SANDBOX_OTHER_MOUNT")
		}
		if err = unmountPreparation(ctx, facts.Origin.Details["majorMinor"]); err != nil {
			return err
		}
		facts, err = lvm.InspectRegisteredVolume(n.Reader.Snapshot(ctx, true), root.Pool, root.Volume)
		if err != nil {
			return err
		}
		if err = initializationScope(facts, root); err != nil {
			return err
		}
	}
	resources := []inventory.Resource{facts.Origin}
	if facts.Filesystem.ID != "" {
		resources = append(resources, facts.Filesystem)
	}
	if err = (ext4.System{}).CheckIdle(ctx, resources, false); err != nil {
		return err
	}
	bound, err := (lvm.Native{Reader: n.Reader}).Open(ctx, facts.PV, check)
	if err != nil {
		return err
	}
	defer bound.Close()
	if facts.Filesystem.ID == "" {
		if !allowFormat || facts.Origin.Filesystem != "" {
			return errors.New("SANDBOX_FORMAT_OUTCOME_UNKNOWN: 上次初始化结果未核实，保留原卷，不重复格式化")
		}
		if err = bound.FormatVolume(ctx, facts.Origin, root.Volume.FSUUID); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		facts, _, err = n.initializationProof(ctx, root)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if err = initializationScope(facts, root); err != nil {
		return err
	}
	verifier, ok := bound.(interface {
		VerifyFilesystem(context.Context, inventory.Resource, string) error
		FilesystemInfo(context.Context, inventory.Resource, string) (ext4info.Info, error)
	})
	if !ok {
		return errors.New("SANDBOX_FILESYSTEM_CHECK_UNAVAILABLE")
	}
	info, err := verifier.FilesystemInfo(ctx, facts.Origin, root.Volume.FSUUID)
	if err != nil {
		return err
	}
	if err = verifyForPreparation(ctx, info, allowFormat, func(ctx context.Context) error {
		return n.replayJournal(ctx, root, check)
	}, func(ctx context.Context) error {
		actual, _, err := n.initializationProof(ctx, root)
		if err != nil {
			return err
		}
		return verifier.VerifyFilesystem(ctx, actual.Origin, root.Volume.FSUUID)
	}); err != nil {
		return err
	}
	if err = check(ctx); err != nil {
		return err
	}
	_, binding, err := n.initializationProof(ctx, root)
	if err != nil {
		return err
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
			if cleanup := unmountPreparation(lease.ForCleanup(ctx), binding.MajorMinor); cleanup != nil {
				result = errors.Join(result, cleanup)
			}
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
		return errors.New("SANDBOX_PREPARE_MOUNT_CHANGED")
	}
	markerErr := sandboxboot.CheckMarker(prepareMount, root)
	if markerErr != nil {
		if _, err = os.Lstat(filepath.Join(prepareMount, ".quickstart-root.json")); !os.IsNotExist(err) {
			return markerErr
		}
		if err = emptyNewFilesystem(dir); err != nil {
			return err
		}
		if err = lease.Run(ctx, "保存沙箱卷身份标记", func() error { return sandboxboot.WriteMarker(prepareMount, root) }); err != nil {
			return err
		}
	}
	for _, name := range []string{".reset", ".commit", ".upgrading"} {
		if _, err = os.Lstat(filepath.Join(prepareMount, name)); !os.IsNotExist(err) {
			return errors.New("SANDBOX_LEGACY_INTENT_PRESENT")
		}
	}
	if err = lease.Run(ctx, "准备标准upper与work，保留已有内容", func() error {
		return prepareDirectories(dir)
	}); err != nil {
		return err
	}
	if err = sandboxboot.CheckMarker(prepareMount, root); err != nil {
		return err
	}
	dir.Close()
	if err = unmountPreparation(ctx, binding.MajorMinor); err != nil {
		return err
	}
	mounted = false
	facts, _, err = n.initializationProof(ctx, root)
	if err != nil {
		return err
	}
	if len(facts.Origin.Mounts) > 0 || len(facts.Filesystem.Mounts) > 0 {
		return errors.New("SANDBOX_UNMOUNT_UNCONFIRMED")
	}
	return check(ctx)
}

func prepareDirectories(dir *os.File) error {
	for _, name := range []string{"upper", "work"} {
		child, err := appmount.OpenAt(dir, name, true)
		if err != nil {
			return err
		}
		// OverlayFS exposes the upper root's mode as '/'. The generic private
		// directory default (0700) would prevent native unprivileged services
		// such as ubus from traversing the system root. Work stays private.
		if name == "upper" {
			if err = unix.Fchmod(int(child.Fd()), 0755); err != nil {
				child.Close()
				return err
			}
		}
		child.Close()
	}
	return unix.Syncfs(int(dir.Fd()))
}

func (n Native) initializationProof(ctx context.Context, root ownership.SandboxRoot) (lvm.RecoveryFacts, writeguard.FilesystemBinding, error) {
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return lvm.RecoveryFacts{}, writeguard.FilesystemBinding{}, err
	}
	return sandboxboot.Proof(n.Reader.Snapshot(ctx, true), root, registry)
}
func initializationScope(f lvm.RecoveryFacts, r ownership.SandboxRoot) error {
	if f.PV.Protected || f.PV.ReadOnly || f.Origin.Protected || f.Origin.ReadOnly || f.Origin.Details["rootSandboxClaim"] != r.Volume.ID || f.Origin.Details["rootSandboxTask"] != r.TaskID {
		return errors.New("SANDBOX_INITIALIZATION_SCOPE_CHANGED")
	}
	for _, resource := range []inventory.Resource{f.Origin, f.Filesystem} {
		if resource.ID == "" {
			continue
		}
		if resource.Protected || resource.ReadOnly {
			return errors.New("SANDBOX_INITIALIZATION_SOURCE_PROTECTED")
		}
		for _, consumer := range resource.Consumers {
			if consumer.ID != r.ConsumerID() && consumer.ID != "mount:"+prepareMount {
				return errors.New("SANDBOX_INITIALIZATION_OTHER_CONSUMER")
			}
		}
	}
	if f.Filesystem.ID != "" && (f.Filesystem.Filesystem != "ext4" || f.Filesystem.Identity.UUID != r.Volume.FSUUID || !f.Filesystem.Identity.Reliable || f.Filesystem.ReadState != inventory.Fresh) {
		return errors.New("SANDBOX_EXISTING_FILESYSTEM_MISMATCH")
	}
	return nil
}
func emptyNewFilesystem(dir *os.File) error {
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if name != "lost+found" {
			return errors.New("SANDBOX_UNRECOGNIZED_CONTENT: 文件系统含未核实内容，保留文件，不重新初始化")
		}
		child, err := appmount.OpenAt(dir, name, false)
		if err != nil {
			return err
		}
		items, readErr := child.Readdirnames(1)
		child.Close()
		if len(items) > 0 || !errors.Is(readErr, io.EOF) {
			return errors.New("SANDBOX_UNRECOGNIZED_CONTENT")
		}
	}
	return nil
}
func unmountPreparation(ctx context.Context, device string) error {
	return lease.Run(ctx, "正常卸载沙箱准备挂载，不强制或延迟卸载", func() error {
		dir, err := appmount.Open(prepareMount, false)
		if err != nil {
			return err
		}
		m, _, err := appmount.Probe(dir)
		dir.Close()
		if err != nil {
			return err
		}
		if m.Target != prepareMount || m.Root != "/" || m.Device != device {
			return errors.New("SANDBOX_PREPARE_MOUNT_CHANGED")
		}
		parent, err := appmount.Open(filepath.Dir(prepareMount), false)
		if err != nil {
			return err
		}
		defer parent.Close()
		return unix.Unmount(fmt.Sprintf("/proc/self/fd/%d/%s", parent.Fd(), filepath.Base(prepareMount)), unix.UMOUNT_NOFOLLOW)
	})
}
