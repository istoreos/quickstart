package sandboxboot

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type Observation struct {
	BootID string                `json:"bootId"`
	LVUUID string                `json:"lvUuid"`
	VGUUID string                `json:"vgUuid"`
	FSUUID string                `json:"fsUuid"`
	Root   inventory.RootOverlay `json:"root"`
}

// Observe shares the firmware verifier with the runtime owner. It never writes
// or acquires a second lease; an execution reboot callback already owns one.
func Observe(ctx context.Context, root ownership.SandboxRoot) (Observation, error) {
	var result Observation
	if !lease.Held(ctx) {
		return result, errors.New("SANDBOX_VERIFICATION_LEASE_REQUIRED")
	}
	rootDirectory, err := os.Open("/")
	if err != nil {
		return result, err
	}
	err = CheckRootMode(rootDirectory)
	rootDirectory.Close()
	if err != nil {
		return result, err
	}
	if err := root.Validate(); err != nil {
		return result, err
	}
	firmware, err := Audit(false)
	if err != nil {
		return result, err
	}
	if firmware.ID() != root.FirmwareID {
		return result, errors.New("SANDBOX_FIRMWARE_CHANGED")
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(string(boot)) == root.BeforeBootID {
		return result, errors.New("SANDBOX_REBOOT_NOT_OBSERVED")
	}
	s := inventory.New(inventory.SystemHost{}).Snapshot(ctx, true)
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return result, err
	}
	facts, _, err := Proof(s, root, registry)
	if err != nil {
		return result, err
	}
	if err = baseProof(s, root); err != nil {
		return result, err
	}
	if err = verifyOverlay(false, facts.Origin.Details["majorMinor"]); err != nil {
		return result, err
	}
	if err = verifyMount("/ext_overlay", facts.Origin.Details["majorMinor"]); err != nil {
		return result, err
	}
	if err = CheckMarker("/ext_overlay", root); err != nil {
		return result, err
	}
	if err = sameControl("/etc/quickstart/storage"); err != nil {
		return result, err
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return result, err
	}
	actualRoot, err := inventory.InspectRootOverlay(raw)
	if err != nil {
		return result, err
	}
	return Observation{BootID: strings.TrimSpace(string(boot)), LVUUID: facts.Origin.Identity.UUID, VGUUID: root.Pool.VGUUID, FSUUID: facts.Filesystem.Identity.UUID, Root: actualRoot}, nil
}
