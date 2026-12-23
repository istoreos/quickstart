package storageguard

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
	"os"
	"syscall"
)

func hotplugOwnedVGs() ([]string, error) {
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return nil, err
	}
	state, _, err := (hostapp.Store{Path: hostapp.StatePath}).Load()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, pool := range registry.Pools {
		if pool.VGUUID != "" {
			out = append(out, pool.VGUUID)
		}
	}
	if state.Pool != nil {
		out = append(out, state.Pool.VGUUID)
	}
	return out, nil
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
