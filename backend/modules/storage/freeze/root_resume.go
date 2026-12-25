package freeze

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// ResumeRootOwned only releases the running root and its exact active thin
// pool dependency. It never activates, reloads, repairs, removes or discovers
// LVs. Canonical ownership and sysfs identity are readable without root I/O;
// probing the suspended filesystem here could deadlock cleanup itself.
func ResumeRootOwned(ctx context.Context, device string, root ownership.SandboxRoot) error {
	if !lease.Held(ctx) || root.Validate() != nil || root.Phase != "active" {
		return errors.New("ROOT_RESUME_OWNER_LEASE_REQUIRED")
	}
	actual, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return err
	}
	if actual == nil || !reflect.DeepEqual(*actual, root) {
		return errors.New("ROOT_RESUME_OWNER_CHANGED")
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	mount, err := inventory.InspectRootOverlay(raw)
	if err != nil || mount.Device != device || mount.MountPoint != "/ext_overlay" {
		return errors.New("ROOT_RESUME_ACTUAL_ROOT_CHANGED")
	}
	if !deviceIdentity.MatchString(device) || !dmIdentity.MatchString(dmUUID(root.Pool, root.Volume)) {
		return errors.New("ROOT_RESUME_DEVICE_INVALID")
	}
	if err = checkMappingUUID(device, dmUUID(root.Pool, root.Volume)); err != nil {
		return err
	}
	poolDevice, poolUUID, err := rootPoolMapping(device, root.Pool, os.ReadDir, os.ReadFile)
	if err != nil {
		return err
	}
	// A thin origin can be active while its pool is suspended. Release the
	// dependency first, otherwise SIGKILL's queued block I/O cannot complete.
	if err = mappingByUUID(poolDevice, poolUUID, true); err != nil {
		return err
	}
	return ownedMapping(device, root.Pool, root.Volume, true)
}

func rootPoolMapping(origin string, pool ownership.Pool, readDir func(string) ([]os.DirEntry, error), readFile func(string) ([]byte, error)) (string, string, error) {
	wanted := "LVM-" + strings.ReplaceAll(pool.VGUUID, "-", "") + strings.ReplaceAll(pool.PoolUUID, "-", "") + "-tpool"
	if !deviceIdentity.MatchString(origin) || !dmIdentity.MatchString(strings.TrimSuffix(wanted, "-tpool")) {
		return "", "", errors.New("ROOT_RESUME_POOL_IDENTITY_INVALID")
	}
	entries, err := readDir("/sys/dev/block/" + origin + "/slaves")
	if err != nil {
		return "", "", err
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "dm-") || strings.ContainsAny(entries[0].Name(), "/\\.") {
		return "", "", errors.New("ROOT_RESUME_POOL_TOPOLOGY_CHANGED")
	}
	dir := "/sys/class/block/" + entries[0].Name()
	uuid, err := readFile(dir + "/dm/uuid")
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(string(uuid)) != wanted {
		return "", "", errors.New("ROOT_RESUME_POOL_CHANGED")
	}
	device, err := readFile(dir + "/dev")
	if err != nil {
		return "", "", err
	}
	bound := strings.TrimSpace(string(device))
	if !deviceIdentity.MatchString(bound) || bound == origin {
		return "", "", errors.New("ROOT_RESUME_POOL_DEVICE_CHANGED")
	}
	return bound, wanted, nil
}
