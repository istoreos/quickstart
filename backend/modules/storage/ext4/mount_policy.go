package ext4

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type existingFilesystemMounter interface {
	MountExistingFilesystem(context.Context, inventory.Resource, string, writeguard.FilesystemBinding) error
}

// ConfigureMount is the existing complete UUID policy writer shared with LVM.
// The legacy Fstab(false) only disables existing entries; it cannot establish
// the policy for a newly created filesystem.
type explicitMountPolicy interface {
	ConfigureMount(context.Context, string, string, bool) error
	CheckFstabMode(context.Context, string, string, bool) error
	CheckNoPendingFstab(context.Context) error
}

type editorFilesystemMountPolicy interface {
	ConfigureFilesystemMount(context.Context, string, string, bool, string) error
	CheckFilesystemFstabMode(context.Context, string, string, bool, string) error
}

func (m *Service) checkMountPolicy(ctx context.Context, automatic *bool, mounting, application bool) error {
	if automatic == nil {
		return nil // Existing signed plans and omitted requests retain their behavior.
	}
	if !mounting {
		return errors.New("MOUNT_POLICY_SCOPE_INVALID")
	}
	if *automatic {
		return nil
	}
	if application {
		return errors.New("APPLICATION_BOOT_POLICY_PROTECTED")
	}
	policy, ok := m.provider.(explicitMountPolicy)
	if !ok {
		return errors.New("MOUNT_POLICY_UNAVAILABLE")
	}
	return policy.CheckNoPendingFstab(ctx)
}

func (m *Service) saveMountPolicy(ctx context.Context, uuid, target string, automatic *bool) error {
	if automatic == nil || *automatic {
		if err := m.provider.Fstab(ctx, uuid, target, true); err != nil {
			return err
		}
		return m.provider.CheckFstab(ctx, uuid, target)
	}
	policy, ok := m.provider.(explicitMountPolicy)
	if !ok {
		return errors.New("MOUNT_POLICY_UNAVAILABLE")
	}
	if err := policy.ConfigureMount(ctx, uuid, target, false); err != nil {
		return err
	}
	return policy.CheckFstabMode(ctx, uuid, target, false)
}
