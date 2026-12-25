package storageguard

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func missingProtectedList(raw []byte, path, code string) error {
	if raw != nil {
		return nil
	}
	old, err := hotplug.ReadOwnedVGList(path)
	if err == nil && len(old) != 0 {
		err = errors.New(code)
	}
	return err
}

// ReconcileOwnedVGLists backfills pre-existing ownership after an upgrade and
// repairs a projection left between the two atomic renames by an interruption.
func ReconcileOwnedVGLists(ctx context.Context) error {
	return lease.Run(ctx, "同步卷热插拔归属名单", func() error {
		return reconcileOwnedVGLists(
			ownership.Store{Path: ownership.Path},
			hostapp.Store{Path: hostapp.StatePath},
			hotplug.SystemVGListPath,
			hotplug.HostAppVGListPath,
		)
	})
}

func reconcileOwnedVGLists(systemStore ownership.Store, appStore hostapp.Store, systemList, appList string) error {
	registry, systemRaw, systemErr := systemStore.Load()
	if systemErr == nil && systemRaw == nil {
		systemErr = missingProtectedList(systemRaw, systemList, "OWNERSHIP_MISSING_WITH_PROTECTED_VGS")
	}
	if systemErr == nil {
		vgs := make([]string, 0, len(registry.Pools))
		for _, pool := range registry.Pools {
			if pool.VGUUID != "" {
				vgs = append(vgs, pool.VGUUID)
			}
		}
		systemErr = hotplug.PublishOwnedVGList(systemList, vgs)
	}
	state, appRaw, appErr := appStore.Load()
	if appErr == nil && appRaw == nil {
		appErr = missingProtectedList(appRaw, appList, "LIGHTHOST_STATE_MISSING_WITH_PROTECTED_VGS")
	}
	if appErr == nil {
		var vgs []string
		if state.Pool != nil {
			vgs = []string{state.Pool.VGUUID}
		}
		appErr = hotplug.PublishOwnedVGList(appList, vgs)
	}
	return errors.Join(systemErr, appErr)
}
