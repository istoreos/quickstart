package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
)

func filesystemSessionProbe(ctx context.Context, deleteNative bool) (map[string]any, error) {
	beforeHash, err := configHash()
	if err != nil {
		return nil, err
	}
	md, target := "/dev/md124", "/mnt/quickstart-m04-3d0a-filesystem"
	config, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(config), md) {
		return nil, errors.New("probe MD configured")
	}
	for _, entry := range []string{md, "/sys/class/block/md124"} {
		if _, err = os.Lstat(entry); !os.IsNotExist(err) {
			return nil, errors.New("probe MD occupied")
		}
	}
	members, pins, err := memberFixtures(ctx, 2)
	if err != nil {
		return nil, err
	}
	for _, pin := range pins {
		pin.Close()
	}
	roots := []string{}
	for _, member := range members {
		roots = append(roots, strings.TrimSuffix(member, "p1"))
	}
	reader := inventory.New(inventory.SystemHost{})
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	type observation struct {
		array inventory.Resource
		parts []string
		hash  string
	}
	observed := make(chan observation, 1)
	task, err := runSessionProbe(ctx, reader, manager, "raid/create", map[string]any{"level": "raid1", "devicePaths": roots}, []probeTarget{{roots[0], "erase"}, {roots[1], "erase"}}, []string{"raid", "partition", "raid:raid1", "ext4", "ext4-mount", "mount", "persistent-mount"}, nil, func(taskCtx context.Context, s *raidexec.Session) error {
		parts := []string{}
		for _, root := range roots {
			if err := s.Erase(taskCtx, root); err != nil {
				return err
			}
			part, err := s.MakeRaidPart(taskCtx, root)
			if err != nil {
				return err
			}
			parts = append(parts, part)
		}
		if err := s.CreateArray(taskCtx, md, "1", parts); err != nil {
			return err
		}
		if _, err := s.FormatCreated(taskCtx, md); err != nil {
			return err
		}
		if err := s.MountCreated(taskCtx, md, target); err != nil {
			return err
		}
		if err := s.PersistCreatedMount(taskCtx, md, target); err != nil {
			return err
		}
		data := []byte("quickstart m04 real RAID EXT4 mounted data\n")
		file, err := os.OpenFile(filepath.Join(target, "sentinel"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(data)
		if err == nil {
			err = file.Sync()
		}
		file.Close()
		if err != nil {
			return err
		}
		array, err := readProbeArray(taskCtx, reader, md)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		observed <- observation{array: array, parts: parts, hash: hex.EncodeToString(sum[:])}
		return nil
	})
	if err != nil {
		return map[string]any{"status": "failed", "scope": "native RAID filesystem session only", "task": task}, err
	}
	actual := <-observed
	data, err := os.ReadFile(filepath.Join(target, "sentinel"))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != actual.hash {
		return nil, errors.New("mounted file did not preserve written bytes")
	}
	uuid := actual.array.Details["filesystemUUID"]
	if !filesystemUUIDForProbe(uuid) {
		return nil, errors.New("probe filesystem UUID not verified")
	}
	// Explicit fixture cleanup after a successful task: only this actual mount
	// and this generated UUID entry. Keep the disabled entry inspectable.
	if !sameProbePaths(actual.array.Mounts, []string{target}) {
		return nil, errors.New("cleanup mount scope changed")
	}
	system := ext4.System{}
	var deleteTask execution.Task
	if deleteNative {
		targets := []probeTarget{{md, "array"}}
		for _, part := range actual.parts {
			targets = append(targets, probeTarget{part, "array"})
		}
		deleteTask, err = runSessionProbe(ctx, reader, manager, "raid/delete", map[string]any{"path": md, "mountPath": target, "members": actual.parts}, targets, []string{"raid"}, nil, func(taskCtx context.Context, s *raidexec.Session) error {
			if err := s.Unmount(taskCtx, target); err != nil {
				return err
			}
			got, err := s.ArrayUUID(taskCtx, md)
			if err != nil {
				return err
			}
			if strings.ReplaceAll(got, ":", "") != strings.ReplaceAll(actual.array.Identity.UUID, "-", "") {
				return errors.New("delete UUID changed")
			}
			return s.Delete(taskCtx, md, actual.parts)
		})
		if err != nil {
			return map[string]any{"status": "failed", "createTask": task, "deleteTask": deleteTask}, err
		}
	} else if err = system.Unmount(ctx, target); err != nil {
		return nil, err
	}
	if err = system.Fstab(ctx, uuid, target, false); err != nil {
		return nil, err
	}
	var cleanup map[string]any
	if !deleteNative {
		array, err := readProbeArray(ctx, reader, md)
		if err != nil {
			return nil, err
		}
		if len(array.Mounts) != 0 {
			return nil, errors.New("probe mount remained active")
		}
		cleanup, err = cleanupProbeArray(ctx, array, actual.parts)
		if err != nil {
			return nil, err
		}
	} else {
		cleanup = map[string]any{"status": "passed", "nativeDeleteTask": deleteTask}
	}
	afterHash, err := configHash()
	if err != nil || afterHash != beforeHash {
		return nil, errors.New("system mdadm configuration changed")
	}
	return map[string]any{"status": "passed", "scope": "actual signed task/session through RAID1 creation, EXT4 format, safe native mount, generated UUID boot entry and fsynced file; explicit fixture cleanup only after success; production facade not yet wired", "task": task, "arrayWhileMounted": actual.array, "mount": target, "filesystemUUID": uuid, "fileSHA256": actual.hash, "generatedFstabEntryAfterCleanup": "disabled, retained for inspection", "cleanup": cleanup, "systemConfigHashBefore": beforeHash, "systemConfigHashAfter": afterHash}, nil
}
func filesystemUUIDForProbe(uuid string) bool {
	return len(uuid) == 36 && strings.Count(uuid, "-") == 4
}
func sameProbePaths(a, b []string) bool {
	return len(a) == len(b) && strings.Join(a, "\n") == strings.Join(b, "\n")
}
