package storageguard

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
	"os"
	"syscall"
)

func hotplugOwnedVGs() ([]string, error) {
	system, app, err := ownedVGSources()
	return append(system, app...), err
}

func ownedVGSources() ([]string, []string, error) {
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return nil, nil, err
	}
	state, _, err := (hostapp.Store{Path: hostapp.StatePath}).Load()
	if err != nil {
		return nil, nil, err
	}
	var system []string
	for _, pool := range registry.Pools {
		if pool.VGUUID != "" {
			system = append(system, pool.VGUUID)
		}
	}
	var app []string
	if state.Pool != nil {
		app = append(app, state.Pool.VGUUID)
	}
	return system, app, nil
}

// ReconcileOwnedVGLists backfills pre-existing ownership after an upgrade and
// repairs a projection left between the two atomic renames by an interruption.
func ReconcileOwnedVGLists(ctx context.Context) error {
	return lease.Run(ctx, "同步卷热插拔归属名单", func() error {
		system, app, err := ownedVGSources()
		if err != nil {
			return err
		}
		if err = hotplug.PublishOwnedVGList(hotplug.SystemVGListPath, system); err != nil {
			return err
		}
		return hotplug.PublishOwnedVGList(hotplug.HostAppVGListPath, app)
	})
}

func runBlockHotplug() error {
	if os.Geteuid() != 0 {
		return errors.New("block hotplug requires root")
	}
	guard := hotplug.Guard{ReadFile: os.ReadFile, OwnedVGs: hotplugOwnedVGs}
	if skip, err := hotplug.EditorSuppressed(os.Getenv("DEVNAME")); err != nil || skip {
		return err
	}
	return guard.Run(os.Getenv("ACTION"), os.Getenv("DEVNAME"), func(pin *os.File) error {
		if pin != nil {
			if _, err := unix.FcntlInt(pin.Fd(), unix.F_SETFD, 0); err != nil {
				return err
			}
		}
		return syscall.Exec("/sbin/block", []string{"block", "hotplug"}, os.Environ())
	})
}
