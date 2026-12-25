package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

const faultImage = labsource.BaseDir + "/m10-3d0a-backup-fault.img"
const faultMount = "/mnt/quickstart-m10-3d0a-fault"
const faultWorkspace = "/mnt/quickstart-m07-3d0a/m10-3d0a/fault-workspace-1"
const faultBytes = 96 * 1024 * 1024

type faultFilesystem struct {
	Version  int    `json:"version"`
	ImageKey string `json:"imageKey"`
	UUID     string `json:"uuid"`
}

func faultStore() statefile.Store {
	return statefile.Store{Path: filepath.Join(toolsDir, "fault-filesystem.json"), Limit: 4096}
}
func fixedCommand(ctx context.Context, command string, args ...string) (string, error) {
	raw, err := exec.CommandContext(ctx, command, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("fixture %s failed: %w: %.2048s", filepath.Base(command), err, raw)
	}
	return strings.TrimSpace(string(raw)), nil
}

func setupFaultFilesystem(ctx context.Context) (faultFilesystem, error) {
	var state faultFilesystem
	raw, err := faultStore().Load(&state)
	if err != nil {
		return state, err
	}
	if raw != nil {
		return state, verifyFaultFilesystem(state)
	}
	var capacity unix.Statfs_t
	if err = unix.Statfs(labsource.BaseDir, &capacity); err != nil {
		return state, err
	}
	if uint64(capacity.Bavail)*uint64(capacity.Bsize) < 2*faultBytes {
		return state, errors.New("fixture image requires 192 MiB host free space")
	}
	// Never format a preexisting file, even after a partial setup failure.
	file, err := os.OpenFile(faultImage, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return state, err
	}
	defer file.Close()
	if err = file.Truncate(faultBytes); err != nil {
		return state, err
	}
	if err = labsource.Enroll(faultImage); err != nil {
		return state, err
	}
	// The formatter receives only this newly created regular file descriptor.
	format := exec.CommandContext(ctx, "mkfs.ext4", "-q", "-F", "-m", "0", "-b", "4096", "-L", "qs-m10-fault", "/proc/self/fd/3")
	format.ExtraFiles = []*os.File{file}
	if output, err := format.CombinedOutput(); err != nil {
		return state, fmt.Errorf("new fixture format: %w: %.2048s", err, output)
	}
	if err = file.Sync(); err != nil {
		return state, err
	}
	state.Version = 1
	if state.ImageKey, err = labsource.VerifyImage(faultImage); err != nil {
		return state, err
	}
	if state.UUID, err = fixedCommand(ctx, "blkid", "-s", "UUID", "-o", "value", faultImage); err != nil {
		return state, err
	}
	if _, err = faultStore().Save(state, nil); err != nil {
		return state, err
	}
	return state, verifyFaultFilesystem(state)
}

func verifyFaultFilesystem(state faultFilesystem) error {
	if state.Version != 1 || !regexp.MustCompile(`^[a-f0-9-]{36}$`).MatchString(state.UUID) {
		return errors.New("fixture filesystem record invalid")
	}
	key, err := labsource.VerifyImage(faultImage)
	if err != nil || key != state.ImageKey {
		return errors.New("fixture image identity changed")
	}
	return nil
}

func faultResource(ctx context.Context, state faultFilesystem, attach bool) (inventory.Resource, error) {
	if err := verifyFaultFilesystem(state); err != nil {
		return inventory.Resource{}, err
	}
	list, err := fixedCommand(ctx, "losetup", "-j", faultImage)
	if err != nil {
		return inventory.Resource{}, err
	}
	if list == "" && attach {
		// Mark this fixture disabled for automatic mounting before attaching it.
		if err = (ext4.System{}).Fstab(ctx, state.UUID, faultMount, false); err != nil {
			return inventory.Resource{}, err
		}
		if _, err = fixedCommand(ctx, "losetup", "--find", "--show", "--sector-size", "4096", faultImage); err != nil {
			return inventory.Resource{}, err
		}
	}
	reader := inventory.New(inventory.SystemHost{})
	var found inventory.Resource
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "filesystem" && r.Identity.UUID == state.UUID {
			if found.ID != "" {
				return found, errors.New("fixture filesystem identity collision")
			}
			found = r
		}
	}
	if found.ID == "" || !found.Identity.Reliable || !strings.HasPrefix(found.CurrentPath, "/dev/loop") {
		return found, errors.New("enrolled fixture loop filesystem unavailable")
	}
	kernel := filepath.Base(found.CurrentPath)
	key, err := labsource.Verify(kernel)
	if err != nil || key != state.ImageKey {
		return found, errors.New("fixture loop backing identity differs")
	}
	return found, nil
}

func faultProbe(ctx context.Context, mode string) (any, error) {
	if mode == "fault-setup" || mode == "fault-remount" {
		reader := inventory.New(inventory.SystemHost{})
		tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
		var result any
		err := tasks.WithHostLease(ctx, func(ctx context.Context) error {
			var err error
			result, err = faultProbeUnlocked(ctx, mode)
			return err
		})
		return result, err
	}
	// The remaining modes intentionally inject failures past an active task's
	// host lease, only into this enrolled filesystem, never a production path.
	return faultProbeUnlocked(ctx, mode)
}

func faultProbeUnlocked(ctx context.Context, mode string) (any, error) {
	var state faultFilesystem
	var err error
	if mode == "fault-setup" {
		state, err = setupFaultFilesystem(ctx)
	} else {
		_, err = faultStore().Load(&state)
		if err == nil {
			err = verifyFaultFilesystem(state)
		}
	}
	if err != nil {
		return nil, err
	}
	resource, err := faultResource(ctx, state, mode == "fault-setup")
	if err != nil {
		return nil, err
	}
	reader := inventory.New(inventory.SystemHost{})
	if mode == "fault-setup" || mode == "fault-remount" {
		if len(resource.Mounts) == 0 {
			if err = (ext4.System{}).CheckMount(ctx, ext4.MountIntent{UUID: state.UUID, Source: resource.CurrentPath, Target: faultMount}); err != nil {
				return nil, err
			}
			if err = (ext4.System{}).Mount(ctx, resource, faultMount); err != nil {
				return nil, err
			}
		} else if len(resource.Mounts) != 1 || resource.Mounts[0] != faultMount {
			return nil, errors.New("unexpected fixture mount")
		}
		root, _, err := recovery.BindDirectory(ctx, reader, resource.ID, faultMount)
		if err != nil {
			return nil, err
		}
		file, _, err := recovery.OpenDirectory(ctx, reader, root)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		for _, name := range []string{"repo-missing", "repo-full", "repo-view", "repo-cancel", "repo-crash", "repo-control"} {
			for _, suffix := range []string{"", "-v2", "-v3", "-v4"} {
				if err = unix.Mkdirat(int(file.Fd()), name+suffix, 0700); err != nil && err != unix.EEXIST {
					return nil, err
				}
			}
		}
		if mode == "fault-setup" {
			var workspaceFS string
			for _, r := range reader.Snapshot(ctx, true).Resources {
				if r.Kind == "filesystem" && r.Identity.UUID == "937f5bb8-9827-4809-ba8f-17a605c73175" {
					if workspaceFS != "" {
						return nil, errors.New("M07 workspace UUID collision")
					}
					workspaceFS = r.ID
				}
			}
			parent, _, err := recovery.BindDirectory(ctx, reader, workspaceFS, filepath.Dir(faultWorkspace))
			if err != nil {
				return nil, err
			}
			parentFile, _, err := recovery.OpenDirectory(ctx, reader, parent)
			if err != nil {
				return nil, err
			}
			defer parentFile.Close()
			if err = unix.Mkdirat(int(parentFile.Fd()), filepath.Base(faultWorkspace), 0700); err != nil && err != unix.EEXIST {
				return nil, err
			}
		}
		return map[string]any{"status": "own-fixture-mounted", "filesystem": state, "resourceId": resource.ID, "mount": faultMount}, nil
	}
	if len(resource.Mounts) != 1 || resource.Mounts[0] != faultMount {
		return nil, errors.New("fixture mount absent or changed")
	}
	if mode == "fault-unmount" {
		if err = unix.Unmount(faultMount, 0); err != nil {
			return nil, err
		}
		return map[string]any{"status": "own-fixture-unmounted", "uuid": state.UUID}, nil
	}
	binding, _, err := recovery.BindDirectory(ctx, reader, resource.ID, faultMount)
	if err != nil {
		return nil, err
	}
	root, _, err := recovery.OpenDirectory(ctx, reader, binding)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if mode == "fault-clear-fill" {
		err = unix.Unlinkat(int(root.Fd()), ".quickstart-fill", 0)
		if err == unix.ENOENT {
			err = nil
		}
		return map[string]any{"status": "own-fixture-fill-removed"}, err
	}
	if mode == "fault-fill" {
		fd, err := unix.Openat(int(root.Fd()), ".quickstart-fill", unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
		if err != nil {
			return nil, err
		}
		file := os.NewFile(uintptr(fd), "own-fixture-fill")
		defer file.Close()
		block := make([]byte, 4096)
		written := 0
		for written <= faultBytes {
			n, writeError := file.Write(block)
			written += n
			if writeError != nil {
				if !errors.Is(writeError, unix.ENOSPC) {
					return nil, writeError
				}
				if err = file.Sync(); err != nil && !errors.Is(err, unix.ENOSPC) {
					return nil, err
				}
				var space unix.Statfs_t
				if err = unix.Fstatfs(int(root.Fd()), &space); err != nil {
					return nil, err
				}
				return map[string]any{"status": "own-fixture-enospc", "bytesWritten": written, "availableBlocks": space.Bavail, "uuid": state.UUID}, nil
			}
		}
		return nil, errors.New("fixture fill exceeded its exclusive 96 MiB bound")
	}
	return nil, errors.New("unknown fixed fixture mode")
}
