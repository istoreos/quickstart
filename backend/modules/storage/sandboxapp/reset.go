package sandboxapp

import (
	"context"
	"errors"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// Runtime reset methods qualify only. The destructive effect exists solely in
// the versioned immutable pre-root owner, never in the running backend.
type resetRuntime interface {
	CheckReset(context.Context, ownership.SandboxRoot) error
	InspectResetMount(context.Context, ownership.SandboxRoot) (sandboxboot.ResetMountConfig, error)
	InspectReset(context.Context, ownership.SandboxRoot) (sandboxboot.ResetBinding, error)
}

func (n Native) InspectResetMount(ctx context.Context, root ownership.SandboxRoot) (sandboxboot.ResetMountConfig, error) {
	var empty sandboxboot.ResetMountConfig
	fw, err := sandboxboot.Audit(false)
	if err != nil {
		return empty, err
	}
	if !fw.RootResetConfigCapable() || fw.ID() != root.FirmwareID {
		return empty, errors.New("ROOT_RESET_MOUNT_CONFIG_BOOT_UNAVAILABLE: 当前固件缺少已核实的独立挂载配置保护，暂不能重置")
	}
	if err = (ext4.System{}).CheckNoPendingFstab(ctx); err != nil {
		return empty, err
	}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return empty, err
	}
	return sandboxboot.InspectResetMountConfig(ctx, root, registry, false)
}

func (n Native) CheckReset(ctx context.Context, root ownership.SandboxRoot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	firmware, err := sandboxboot.Audit(false)
	if err != nil {
		return err
	}
	if !firmware.RootResetCapable() || firmware.ID() != root.FirmwareID {
		return errors.New("SANDBOX_RESET_BOOT_PROTOCOL_UNAVAILABLE: 当前固件尚未核实离线重置能力")
	}
	return nil
}

func (n Native) InspectReset(ctx context.Context, root ownership.SandboxRoot) (sandboxboot.ResetBinding, error) {
	var binding sandboxboot.ResetBinding
	if err := n.CheckReset(ctx, root); err != nil {
		return binding, err
	}
	mount, err := n.InspectResetMount(ctx, root)
	if err != nil {
		return binding, err
	}
	base, err := sandboxboot.SampleBase(ctx, root)
	if err != nil {
		return binding, err
	}
	runtime, err := sandboxboot.CurrentRuntime()
	if err != nil {
		return binding, err
	}
	if err = sandboxboot.CheckBaseRuntime(ctx, root, runtime, false); err != nil {
		return binding, err
	}
	return sandboxboot.ResetBinding{Base: base, Runtime: runtime, MountConfig: mount}, nil
}

func (n Service) resetHeadroom(s inventory.Snapshot, root ownership.SandboxRoot) error {
	registry, _, err := n.Ownership.Load()
	if err != nil {
		return err
	}
	facts, _, err := sandboxboot.Proof(s, root, registry)
	if err != nil {
		return err
	}
	size, err := strconv.ParseUint(root.Volume.ReservationBytes, 10, 64)
	if err != nil {
		return err
	}
	return lvm.RootWriteHeadroom(facts.Pool, size)
}

func (n Service) compileReset(ctx context.Context, s inventory.Snapshot, d MaintenanceDraft) (maintenanceParameters, error) {
	// Reuse running-root/ownership/freeze/point/journal qualification without
	// creating an exit plan or changing its protocol.
	p, err := n.compileMaintenance(ctx, s, MaintenanceDraft{Action: "exit", ResourceID: d.ResourceID})
	if err != nil {
		return p, err
	}
	runtime, ok := n.Preparation.(resetRuntime)
	if !ok {
		return p, errors.New("SANDBOX_RESET_UNAVAILABLE")
	}
	if err = n.resetHeadroom(s, p.Root); err != nil {
		return p, err
	}
	binding, err := runtime.InspectReset(ctx, p.Root)
	if err != nil {
		return p, err
	}
	if !binding.Valid(p.Root) || !binding.MountConfig.Valid() {
		return p, errors.New("SANDBOX_RESET_BINDING_INVALID")
	}
	p.Action, p.Reset = "reset", &binding
	return p, nil
}
