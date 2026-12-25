package writeguard

import (
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"os"
	"path/filepath"
	"strings"
)

// ValidateMountDestination performs no mkdir, unmount, or configuration writes.
func ValidateMountDestination(s inventory.Snapshot, source, path string) error {
	path = strings.TrimSpace(path)
	clean := filepath.Clean(path)
	if !filepath.IsAbs(path) || clean != path || strings.ContainsAny(path, "\x00\r\n") {
		return deny("INVALID_MOUNT_TARGET", "", "挂载目录必须为规范的绝对路径")
	}
	for _, protected := range []string{"/", "/boot", "/rom", "/overlay", "/ext_overlay", "/dev", "/proc", "/sys", "/etc", "/bin", "/sbin", "/lib", "/usr", "/run"} {
		if clean == protected || (protected != "/" && strings.HasPrefix(clean, protected+"/")) {
			return deny("SYSTEM_MOUNT_TARGET", "", "不能覆盖系统使用的位置")
		}
	}
	for _, r := range s.Resources {
		for _, mount := range r.Mounts {
			if (mount == path && r.CurrentPath != source) || (mount != "/" && strings.HasPrefix(mount, path+"/")) {
				return deny("MOUNT_TARGET_BUSY", r.ID, "目标或子目录已有其他挂载")
			}
		}
	}
	for current := clean; current != "/"; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return deny("UNSAFE_MOUNT_TARGET", "", "挂载路径不能经过符号链接或普通文件")
		}
	}
	if entries, err := os.ReadDir(clean); err == nil && len(entries) > 0 {
		own := false
		for _, r := range s.Resources {
			if r.CurrentPath == source {
				for _, mount := range r.Mounts {
					if mount == path {
						own = true
					}
				}
			}
		}
		if !own {
			return deny("MOUNT_TARGET_NOT_EMPTY", "", "目标目录已有文件，不能被挂载遮盖")
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
