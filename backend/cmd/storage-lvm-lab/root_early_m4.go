package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

type earlyM4Host struct{ inventory.SystemHost }

func (h earlyM4Host) ReadFile(path string) ([]byte, error) {
	if path == ownership.Path {
		return h.SystemHost.ReadFile(filepath.Join(sandboxboot.BaseControl, "system-volumes.json"))
	}
	return h.SystemHost.ReadFile(path)
}

// Reproduce the pre-udev naming environment without another boot or mutation
// of the mounted host. All mounts exist only in the child's private namespace;
// block/character nodes retain the real kernel device numbers. No formatter,
// LV activation or boot control write is invoked.
func inspectRootEarlyM4(ctx context.Context, worker bool) (map[string]any, error) {
	result := map[string]any{"kind": "owned-M4-readonly-pre-udev-root-proof", "writesBootControl": false}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || strings.TrimSpace(string(boot)) != "29ee535b-03da-4c8e-b171-461e365a2586" {
		return result, errors.New("EXCLUSIVE_M4_FAILED_BOOT_REQUIRED")
	}
	serial, err := os.ReadFile("/sys/class/block/nvme0n1/device/serial")
	if err != nil || strings.TrimSpace(string(serial)) != "QS-M4-ROOT-20261130" {
		return result, errors.New("EXCLUSIVE_M4_NVME_REQUIRED")
	}
	if !worker {
		cmd := exec.CommandContext(ctx, "/proc/self/exe", "root-early-m4-worker")
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNS}
		raw, runErr := cmd.Output()
		if err = json.Unmarshal(raw, &result); err != nil {
			return result, errors.Join(runErr, err)
		}
		if diagnostic, ok := result["error"].(string); ok && runErr != nil {
			return result, errors.New(diagnostic)
		}
		return result, runErr
	}
	if err = unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return result, err
	}
	for _, name := range []string{"proc", "sys", "tmp", "overlay"} {
		if err = unix.Mount("/"+name, "/rom/"+name, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
			return result, err
		}
	}
	if err = unix.Mount("tmpfs", "/rom/dev", "tmpfs", 0, "mode=0755,size=1M"); err != nil {
		return result, err
	}
	if err = filepath.WalkDir("/dev", func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == "/dev" {
			return nil
		}
		name := filepath.Base(path)
		if strings.HasPrefix(name, "dm-") && filepath.Dir(path) == "/dev" {
			return nil
		}
		target := "/rom" + path
		if entry.IsDir() {
			if filepath.Dir(path) == "/dev" && (name == "mapper" || strings.HasPrefix(name, "qs_")) {
				return os.Mkdir(target, 0755)
			}
			return filepath.SkipDir
		}
		var stat unix.Stat_t
		if err := unix.Lstat(path, &stat); err != nil {
			return err
		}
		switch stat.Mode & unix.S_IFMT {
		case unix.S_IFBLK, unix.S_IFCHR:
			return unix.Mknod(target, stat.Mode, int(stat.Rdev))
		case unix.S_IFLNK:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		return nil
	}); err != nil {
		return result, err
	}
	if err = unix.Chroot("/rom"); err != nil {
		return result, err
	}
	if err = os.Chdir("/"); err != nil {
		return result, err
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.TaskID != "8603256d767a0087be2a9949a2a6c5bc752339058556c405081b44a6c0af7158" {
		return result, errors.New("M4_ORIGINAL_ASSOCIATION_REQUIRED")
	}
	registry, _, err := (ownership.Store{Path: filepath.Join(sandboxboot.BaseControl, "system-volumes.json")}).Load()
	if err != nil {
		return result, err
	}
	s := inventory.New(earlyM4Host{}).Snapshot(ctx, true)
	result["inventory"] = s
	_, _, err = sandboxboot.Proof(s, *root, registry)
	return result, err
}
