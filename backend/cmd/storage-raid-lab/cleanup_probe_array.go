package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
)

// Cleanup is a separate explicit lab action. A failed production/session step
// never reaches this path and never promises an automatic rollback.
func cleanupProbeArray(ctx context.Context, expected inventory.Resource, memberPaths []string) (map[string]any, error) {
	if expected.CurrentPath != "/dev/md124" || expected.Kind != "md" || !expected.Identity.Reliable || (len(memberPaths) < 2 || len(memberPaths) > 4) {
		return nil, errors.New("unexpected cleanup target")
	}
	before, err := configHash()
	if err != nil {
		return nil, err
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	array, ok := snapshot.Resource(expected.ID)
	if !ok || array.CurrentPath != expected.CurrentPath || array.Identity.Key != expected.Identity.Key || len(array.Parents) != len(memberPaths) || len(array.Mounts) != 0 {
		return nil, errors.New("cleanup array origin changed")
	}
	for _, consumer := range array.Consumers {
		if strings.HasPrefix(consumer.ID, "app:") {
			return nil, errors.New("cleanup array has an application reference")
		}
	}
	handles, err := raidexec.NewHandles()
	if err != nil {
		return nil, err
	}
	defer handles.Close()
	aliases := []string{}
	seen := map[string]bool{}
	for _, id := range array.Parents {
		part, ok := snapshot.Resource(id)
		if !ok || part.Kind != "partition" || len(part.Parents) != 1 {
			return nil, errors.New("cleanup member unknown")
		}
		allowed := false
		for _, path := range memberPaths {
			if part.CurrentPath == path {
				allowed = true
			}
		}
		if !allowed {
			return nil, errors.New("cleanup member not in verified result")
		}
		parent, ok := snapshot.Resource(part.Parents[0])
		if !ok || parent.Kind != "disk" {
			return nil, errors.New("cleanup parent unknown")
		}
		backing, err := os.ReadFile("/sys/class/block/" + filepath.Base(parent.CurrentPath) + "/loop/backing_file")
		if err != nil {
			return nil, err
		}
		image := strings.TrimSpace(string(backing))
		if (image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-0.img") && image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-1.img") && image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-2.img") && image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-3.img")) || seen[image] {
			return nil, errors.New("cleanup backing image not an exact task fixture")
		}
		seen[image] = true
		key, err := labsource.Verify(filepath.Base(parent.CurrentPath))
		if err != nil || key != parent.Identity.Key {
			return nil, errors.New("cleanup image identity changed")
		}
		if _, err = handles.Pin(ctx, reader, parent, false); err != nil {
			return nil, err
		}
		pin, err := handles.Pin(ctx, reader, part, false)
		if err != nil {
			return nil, err
		}
		aliases = append(aliases, pin.Alias())
	}
	md, err := handles.Pin(ctx, reader, array, false)
	if err != nil {
		return nil, err
	}
	if err = md.StopMD(ctx); err != nil {
		return nil, err
	}
	for _, alias := range aliases {
		if _, err = handles.Run(ctx, "明确清理已成功创建的专属测试阵列成员", "mdadm", "--zero-superblock", alias); err != nil {
			return nil, err
		}
	}
	handles.Close()
	after, err := configHash()
	if err != nil || before != after {
		return nil, errors.New("system configuration changed")
	}
	return map[string]any{"status": "passed", "arrayUUID": array.Identity.UUID, "verifiedImages": seen, "systemConfigHashBefore": before, "systemConfigHashAfter": after}, nil
}
