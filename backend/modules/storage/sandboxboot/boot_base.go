package sandboxboot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Shared with normal Prepare: an owner claim reserves the target but never
// substitutes for an actual unmount or releases another consumer implicitly.
func unmountedRoot(facts lvm.RecoveryFacts, root ownership.SandboxRoot) error {
	if len(facts.Origin.Mounts) != 0 || len(facts.Filesystem.Mounts) != 0 {
		return errors.New("SANDBOX_VOLUME_ALREADY_MOUNTED")
	}
	for _, resource := range []inventory.Resource{facts.Origin, facts.Filesystem} {
		for _, consumer := range resource.Consumers {
			if consumer.ID != root.ConsumerID() {
				return errors.New("SANDBOX_OTHER_CONSUMER")
			}
		}
	}
	return nil
}

func beforeRootMount(ctx context.Context, root ownership.SandboxRoot) error {
	if !lease.Held(ctx) {
		return errors.New("SANDBOX_BASE_HOST_LEASE_REQUIRED")
	}
	if root.Validate() != nil || root.Phase != "active" {
		return errors.New("SANDBOX_BOOT_BASE_ACTIVE_OWNER_REQUIRED")
	}
	// bootRecord(true) audits '/' as the immutable squashfs and verifies its
	// kernel/dependency hashes. A runtime upper cannot pretend to be pre-root.
	actual, err := bootRecord(true)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, &root) {
		return errors.New("SANDBOX_CONTROL_CHANGED")
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || !baseUUIDPattern.MatchString(strings.TrimSpace(string(boot))) || strings.TrimSpace(string(boot)) == root.ObservedBootID {
		return errors.New("SANDBOX_BOOT_BASE_NEW_BOOT_REQUIRED")
	}
	registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
	if err != nil {
		return err
	}
	snapshot := inventory.New(bootHost{}).Snapshot(ctx, true)
	facts, _, err := Proof(snapshot, root, registry)
	if err != nil {
		return err
	}
	if err = baseProof(snapshot, root); err != nil {
		return err
	}
	return unmountedRoot(facts, root)
}

// SampleBaseBeforeMount is read-only. A later restore owner must compare it
// with the saved point before any LVM merge. This grants no restore operation.
func SampleBaseBeforeMount(ctx context.Context, root ownership.SandboxRoot) (BaseIdentity, error) {
	if err := beforeRootMount(ctx, root); err != nil {
		return BaseIdentity{}, err
	}
	identity, err := sampleActualBase(ctx, root)
	if err != nil {
		return BaseIdentity{}, err
	}
	if err = beforeRootMount(ctx, root); err != nil {
		return BaseIdentity{}, err
	}
	return identity, nil
}
