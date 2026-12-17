package sandboxapp

import (
	"context"
	"errors"
	"os/exec"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// Native checks prerequisites without writes. Initialize additionally requires
// an already admitted owning task and durable association.
type Native struct{ Reader Reader }

func (n Native) CheckMaintenance(ctx context.Context, root ownership.SandboxRoot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	firmware, err := sandboxboot.Audit(false)
	if err != nil {
		return err
	}
	if !firmware.RootRestoreCapable() || firmware.ID() != root.FirmwareID {
		return errors.New("SANDBOX_MAINTENANCE_BOOT_PROTOCOL_UNAVAILABLE")
	}
	return sandboxboot.CheckBaseProvision(firmware, root.BaseUUID)
}

func (n Native) Check(ctx context.Context, source, base inventory.Resource) (string, error) {
	if n.Reader == nil {
		return "", errors.New("SANDBOX_READER_REQUIRED")
	}
	firmware, err := sandboxboot.Audit(false)
	if err != nil {
		return "", err
	}
	s := n.Reader.Snapshot(ctx, true)
	if err = checkStartupSnapshot(s, source, base, firmware.Kernel); err != nil {
		return "", err
	}
	if err = checkStartupBaseProvision(s, base, firmware); err != nil {
		return "", err
	}
	return firmware.ID(), nil
}

// CheckSnapshot is only for the read-only availability view. It does not force
// a second LVM collection for each displayed volume; admission still uses Check.
func (n Native) CheckSnapshot(ctx context.Context, s inventory.Snapshot, source, base inventory.Resource) (string, error) {
	if n.Reader == nil {
		return "", errors.New("SANDBOX_READER_REQUIRED")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	firmware, err := sandboxboot.Audit(false)
	if err != nil {
		return "", err
	}
	if err = checkStartupSnapshot(s, source, base, firmware.Kernel); err != nil {
		return "", err
	}
	if err = checkStartupBaseProvision(s, base, firmware); err != nil {
		return "", err
	}
	return firmware.ID(), nil
}

func checkStartupBaseProvision(s inventory.Snapshot, base inventory.Resource, fw sandboxboot.Firmware) error {
	if !fw.RootCommitCapable() {
		return nil
	}
	uuid := ""
	for _, fs := range s.Resources {
		if fs.Kind != "filesystem" || len(fs.Parents) != 1 || fs.Parents[0] != base.ID {
			continue
		}
		if uuid != "" || fs.ReadState != inventory.Fresh || fs.Filesystem != "ext4" || fs.Identity.UUID == "" || len(fs.Mounts) != 1 || fs.Mounts[0] != "/overlay" || fs.ReadOnly {
			return errors.New("ROOT_BASE_GENERATION_SOURCE_UNKNOWN")
		}
		uuid = fs.Identity.UUID
	}
	return sandboxboot.CheckBaseProvision(fw, uuid)
}

func checkStartupSnapshot(s inventory.Snapshot, source, base inventory.Resource, kernel string) error {
	actual, ok := s.Resource(source.ID)
	if !ok || actual.ReadState != inventory.Fresh || actual.Identity != source.Identity || actual.CurrentPath != source.CurrentPath || actual.Revision != source.Revision {
		return errors.New("SANDBOX_BOOT_SOURCE_CHANGED")
	}
	actualBase, ok := s.Resource(base.ID)
	if !ok || actualBase.ReadState != inventory.Fresh || actualBase.CurrentPath != base.CurrentPath || !actualBase.Protected {
		return errors.New("SANDBOX_BASE_CHANGED")
	}
	return checkSourceDrivers(s, actual, actualBase, kernel)
}
func (Native) ValidateFormat(ctx context.Context, size uint64) error {
	return (ext4.System{}).ValidateFormat(ctx, size)
}

func (Native) Reboot(ctx context.Context) error {
	// Manager persists awaiting-reboot and releases the host lease first.
	// Successful ubus acceptance is not evidence of a new kernel boot.
	return exec.CommandContext(ctx, "ubus", "call", "system", "reboot").Run()
}

func (Native) Observe(ctx context.Context, root ownership.SandboxRoot) (sandboxboot.Observation, error) {
	return sandboxboot.Observe(ctx, root)
}

var _ Preparation = Native{}
var _ Activation = Native{}
var _ SnapshotPreparation = Native{}
