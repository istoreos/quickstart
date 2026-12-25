package ext4

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/digineo/go-uci"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

// A mount policy stores both the selected path and enabled state, including a
// disabled new UUID. Fstab(false)'s legacy disable-only behavior stays intact.
func configureMountFile(ctx context.Context, dir, uuid, target string, enabled bool, pending func(context.Context) error) error {
	_, err := writeFstabFile(ctx, dir, uuid, target, enabled, fstabPolicy, pending)
	return err
}

// Existing callers retain disable-only semantics; no missing UUID is created.
func updateFstabFile(ctx context.Context, dir, uuid, target string, enabled bool, pending func(context.Context) error) error {
	mode := fstabDisableExisting
	if enabled {
		mode = fstabPolicy
	}
	_, err := writeFstabFile(ctx, dir, uuid, target, enabled, mode, pending)
	return err
}

// Editor mutations must also protect recognized old signatures with no entry.
// The choice is made inside the same private-tree CAS as the existing writer.
func ensureDisabledMountFile(ctx context.Context, dir, uuid, target string, pending func(context.Context) error) (bool, error) {
	return writeFstabFile(ctx, dir, uuid, target, false, fstabEnsureDisabled, pending)
}

func ensureDisabledDataMountFile(ctx context.Context, dir, uuid, target, filesystem string, pending func(context.Context) error) (bool, error) {
	if !dataFilesystemUUID(filesystem, uuid) {
		return false, errors.New("UUID_INVALID")
	}
	return writeFstabFileType(ctx, dir, uuid, target, false, fstabEnsureDisabled, filesystem, pending)
}

// Remove only one verified UUID binding. A disabled entry still reserves its
// target and must be removed before the owning volume can be deleted.
func removeMountFile(ctx context.Context, dir, uuid, target string, pending func(context.Context) error) error {
	_, err := writeFstabFile(ctx, dir, uuid, target, false, fstabRemoveExact, pending)
	return err
}

type fstabMode uint8

const (
	fstabDisableExisting fstabMode = iota
	fstabPolicy
	fstabEnsureDisabled
	fstabRemoveExact
)

func writeFstabFile(ctx context.Context, dir, uuid, target string, enabled bool, writeMode fstabMode, pending func(context.Context) error) (bool, error) {
	return writeFstabFileType(ctx, dir, uuid, target, enabled, writeMode, "ext4", pending)
}

func writeFstabFileType(ctx context.Context, dir, uuid, target string, enabled bool, writeMode fstabMode, filesystem string, pending func(context.Context) error) (bool, error) {
	if !dataFilesystemUUID(filesystem, uuid) || filesystem != "ext4" && filesystem != "btrfs" && filesystem != "exfat" && filesystem != "ntfs" && (enabled || writeMode != fstabEnsureDisabled) {
		return false, errors.New("FILESYSTEM_POLICY_INVALID")
	}
	created := false
	err := lease.Run(ctx, "原子保存UUID开机挂载", func() error {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
			return errors.New("FSTAB_CONFIG_PATH_INVALID")
		}
		for parent := dir; parent != "/"; parent = filepath.Dir(parent) {
			info, err := os.Lstat(parent)
			if err != nil {
				return err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("FSTAB_CONFIG_DIRECTORY_UNSAFE")
			}
		}
		if err := pending(ctx); err != nil {
			return err
		}
		path := filepath.Join(dir, "fstab")
		info, err := os.Lstat(path)
		exists := true
		mode := os.FileMode(0644)
		if os.IsNotExist(err) {
			exists = false
		} else if err != nil {
			return err
		} else {
			if !info.Mode().IsRegular() || info.Size() > 256*1024 {
				return errors.New("FSTAB_CONFIG_FILE_UNSAFE")
			}
			mode = info.Mode().Perm()
		}
		original := []byte{}
		if exists {
			original, err = os.ReadFile(path)
			if err != nil {
				return err
			}
		}
		mounts, err := inventory.ParseFstab(original)
		if err != nil {
			return err
		}
		matches := []inventory.FstabMount{}
		for _, mount := range mounts {
			if strings.EqualFold(mount.UUID, uuid) {
				matches = append(matches, mount)
			}
		}
		if writeMode == fstabRemoveExact {
			if len(matches) != 1 || matches[0].Target != target || matches[0].Device != "" || matches[0].Label != "" || matches[0].Filesystem != "" && matches[0].Filesystem != "ext4" {
				return errors.New("FSTAB_RELEASE_IDENTITY_CHANGED")
			}
			// The UCI tree's DelSection only removes named sections. Our own
			// volume policies are named; preserve legacy anonymous sections.
			if strings.HasPrefix(matches[0].Section, "@") {
				return errors.New("FSTAB_RELEASE_ANONYMOUS_UNSUPPORTED")
			}
			for _, mount := range mounts {
				if mount.Section != matches[0].Section && mount.Target == target {
					return errors.New("FSTAB_TARGET_CONFLICT")
				}
			}
		}
		if writeMode == fstabPolicy || writeMode == fstabEnsureDisabled && len(matches) == 0 {
			if err = validateFstabMounts(mounts, MountIntent{UUID: uuid, Target: target, Mounted: true}); err != nil {
				return err
			}
		}
		stage, err := os.MkdirTemp(dir, ".quickstart-fstab-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		if err = os.WriteFile(filepath.Join(stage, "fstab"), original, 0600); err != nil {
			return err
		}
		tree := uci.NewTree(stage)
		if err = tree.LoadConfig("fstab", true); err != nil {
			return err
		}
		if writeMode == fstabRemoveExact {
			tree.DelSection("fstab", matches[0].Section)
		} else if writeMode == fstabDisableExisting || writeMode == fstabEnsureDisabled && len(matches) > 0 {
			if len(matches) == 0 {
				return nil
			}
			for _, mount := range matches {
				if !tree.Set("fstab", mount.Section, "enabled", "0") {
					return errors.New("FSTAB_DISABLE_FAILED")
				}
			}
		} else {
			if len(matches) > 1 {
				return errors.New("FSTAB_UUID_DUPLICATE")
			}
			section := "quickstart_storage_" + strings.ReplaceAll(strings.ToLower(uuid), "-", "")
			if len(matches) == 1 {
				section = matches[0].Section
			} else {
				sections, _ := tree.GetSections("fstab", "")
				for _, existing := range sections {
					if existing == section {
						return errors.New("FSTAB_SECTION_CONFLICT")
					}
				}
				created = true
				if err = tree.AddSection("fstab", section, "mount"); err != nil {
					return err
				}
			}
			valueEnabled := "0"
			if enabled {
				valueEnabled = "1"
			}
			fstype := filesystem
			if filesystem == "ntfs" && writeMode == fstabPolicy {
				fstype = "ntfs3"
			}
			for key, value := range map[string]string{"uuid": uuid, "target": target, "enabled": valueEnabled, "fstype": fstype} {
				if !tree.Set("fstab", section, key, value) {
					return errors.New("FSTAB_PREPARE_FAILED")
				}
			}
		}
		if err = tree.Commit(); err != nil {
			return err
		}
		updated, err := os.ReadFile(filepath.Join(stage, "fstab"))
		if err != nil {
			return err
		}
		updatedMounts, err := inventory.ParseFstab(updated)
		if err != nil {
			return err
		}
		if writeMode == fstabRemoveExact {
			if len(updatedMounts) != len(mounts)-1 {
				return errors.New("FSTAB_RELEASE_VERIFY_FAILED")
			}
			for _, mount := range updatedMounts {
				if strings.EqualFold(mount.UUID, uuid) {
					return errors.New("FSTAB_RELEASE_VERIFY_FAILED")
				}
			}
		}
		if bytes.Equal(original, updated) {
			return nil
		}
		file, err := os.CreateTemp(dir, ".quickstart-fstab-commit-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		if err = file.Chmod(mode); err == nil {
			_, err = file.Write(updated)
		}
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if err = pending(ctx); err != nil {
			return err
		}
		current, err := os.ReadFile(path)
		if exists {
			if err != nil || !bytes.Equal(current, original) {
				return errors.New("FSTAB_CONFIG_CHANGED: 原配置已变化，未覆盖")
			}
		} else if !os.IsNotExist(err) {
			return errors.New("FSTAB_CONFIG_CHANGED")
		}
		if err = os.Rename(file.Name(), path); err != nil {
			return err
		}
		directory, err := os.Open(dir)
		if err != nil {
			return err
		}
		defer directory.Close()
		return directory.Sync()
	})
	if err != nil {
		return false, err
	}
	return created, nil
}
