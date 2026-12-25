package dockerapp

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

// VerifyStorage checks Docker-managed persistent stores against the pinned
// filesystem. A data-root string alone cannot detect nested mounts or links
// that still send image, volume, or build writes to the old system partition.
func (n Native) VerifyStorage(ctx context.Context, b Binding, driver string, target bool) error {
	root, _, err := n.checked(ctx, b, target)
	if err != nil {
		return err
	}
	defer root.Close()
	return verifyStorageDirectories(root, driver)
}

func verifyStorageDirectories(root *os.File, driver string) error {
	var base unix.Stat_t
	if err := unix.Fstat(int(root.Fd()), &base); err != nil {
		return err
	}
	paths := []string{"buildkit", "containers", "image", "network", "plugins", "runtimes", "swarm", "volumes"}
	switch driver {
	case "overlayfs":
		paths = append(paths, "containerd", "containerd/daemon", "containerd/daemon/io.containerd.snapshotter.v1.overlayfs")
	case "overlay2":
		paths = append(paths, "image/overlay2", "overlay2")
	default:
		return errors.New("DOCKER_RUNTIME_UNSUPPORTED: 未识别 Docker 存储驱动")
	}
	for _, name := range paths {
		child, err := appmount.OpenAt(root, name, false)
		if os.IsNotExist(err) {
			if name == "containerd/daemon" {
				return errors.New("DOCKER_STORE_LOCATION_UNVERIFIED: 缺少受管 containerd 数据目录")
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("DOCKER_STORE_LOCATION_UNVERIFIED: %s: %w", name, err)
		}
		var location unix.Stat_t
		probeErr := unix.Fstat(int(child.Fd()), &location)
		child.Close()
		if probeErr != nil {
			return fmt.Errorf("DOCKER_STORE_LOCATION_UNVERIFIED: %s: %w", name, probeErr)
		}
		if location.Dev != base.Dev {
			return fmt.Errorf("DOCKER_STORE_OUTSIDE_DATA_ROOT: %s 位于其他文件系统", name)
		}
	}
	return nil
}
