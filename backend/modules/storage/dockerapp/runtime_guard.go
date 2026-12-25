package dockerapp

import (
	"errors"
	"path/filepath"
)

// A containerd snapshotter may keep its image data outside Docker's data-root.
// The single-directory handoff is only complete when the managed containerd
// root is inside that directory and follows data-root on the next start.
func supportedRuntime(runtime Runtime) error {
	if runtime.LiveRestore {
		return errors.New("DOCKER_RUNTIME_UNSUPPORTED: 请先关闭 Docker live-restore")
	}
	if runtime.Driver == "overlay2" && !runtime.ContainerdSnapshotter {
		return nil
	}
	if runtime.Driver == "overlayfs" {
		if !runtime.ContainerdSnapshotter {
			return errors.New("DOCKER_RUNTIME_UNSUPPORTED: 无法确认 Docker 使用 containerd overlayfs 快照存储")
		}
		if runtime.ContainerdRoot != filepath.Join(runtime.Path, "containerd", "daemon") {
			return errors.New("DOCKER_CONTAINERD_ROOT_UNSUPPORTED: 未确认 containerd 数据随 Docker data-root 一起迁移，当前向导暂停")
		}
		return nil
	}
	return errors.New("DOCKER_RUNTIME_UNSUPPORTED: 当前 Docker 存储驱动不支持目录迁移")
}
