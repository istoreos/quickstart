package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
)

func cleanupHandlesProbe(ctx context.Context) (map[string]any, error) {
	before, err := configHash()
	if err != nil {
		return nil, err
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	var array inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && r.CurrentPath == "/dev/md123" {
			array = r
		}
	}
	if array.ID == "" || len(array.Parents) != 2 {
		return nil, errors.New("probe array is not the expected two-member fixture")
	}
	handles, err := raidexec.NewHandles()
	if err != nil {
		return nil, err
	}
	defer handles.Close()
	aliases := []string{}
	images := map[string]bool{}
	for _, id := range array.Parents {
		part, ok := snapshot.Resource(id)
		if !ok || part.Kind != "partition" || len(part.Parents) != 1 {
			return nil, errors.New("probe member origin unavailable")
		}
		parent, ok := snapshot.Resource(part.Parents[0])
		if !ok || parent.Kind != "disk" {
			return nil, errors.New("probe parent unavailable")
		}
		backing, err := os.ReadFile("/sys/class/block/" + filepath.Base(parent.CurrentPath) + "/loop/backing_file")
		if err != nil {
			return nil, err
		}
		image := strings.TrimSpace(string(backing))
		if image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-0.img") && image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-1.img") {
			return nil, errors.New("not the exact task probe image")
		}
		identity, err := labsource.Verify(filepath.Base(parent.CurrentPath))
		if err != nil || identity != parent.Identity.Key || images[image] {
			return nil, errors.New("probe image identity not verified")
		}
		images[image] = true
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
		if _, err = handles.Run(ctx, "清理已核实的失败测试阵列成员", "mdadm", "--zero-superblock", alias); err != nil {
			return nil, err
		}
	}
	handles.Close()
	after, err := configHash()
	if err != nil || before != after {
		return nil, errors.New("system config changed")
	}
	return map[string]any{"status": "passed", "scope": "cleanup only the failed task-owned md123 probe after exact enrolled member-image identity verification", "arrayUUID": array.Identity.UUID, "images": images, "systemConfigHashBefore": before, "systemConfigHashAfter": after}, nil
}

func handlesProbe(ctx context.Context) (map[string]any, error) {
	before, err := configHash()
	if err != nil {
		return nil, err
	}
	members, preparationPins, err := memberFixtures(ctx, 3)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, file := range preparationPins {
			file.Close()
		}
	}()
	handles, err := raidexec.NewHandles()
	if err != nil {
		return nil, err
	}
	defer handles.Close()
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	parts := []*raidexec.Handle{}
	for _, member := range members {
		var parent, part inventory.Resource
		for _, r := range snapshot.Resources {
			if r.Kind == "partition" && r.CurrentPath == member {
				part = r
			}
		}
		if len(part.Parents) != 1 {
			return nil, errors.New("fixture parent unknown")
		}
		parent, ok := snapshot.Resource(part.Parents[0])
		if !ok || parent.Kind != "disk" {
			return nil, errors.New("fixture parent unavailable")
		}
		if _, err = handles.Pin(ctx, reader, parent, false); err != nil {
			return nil, err
		}
		pin, err := handles.Pin(ctx, reader, part, false)
		if err != nil {
			return nil, err
		}
		parts = append(parts, pin)
	}
	md := "/dev/md123"
	config, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(config), md) {
		return nil, errors.New("probe MD configured")
	}
	if _, err = os.Lstat(md); !os.IsNotExist(err) {
		return nil, errors.New("probe MD exists")
	}
	if _, err = os.Stat("/sys/class/block/md123"); !os.IsNotExist(err) {
		return nil, errors.New("probe MD kernel slot exists")
	}
	if _, err = handles.Run(ctx, "原生句柄创建实验", "mdadm", "--create", md, "--run", "--quiet", "--homehost=any", "--raid-devices=2", "--level=1", parts[0].Alias(), parts[1].Alias()); err != nil {
		return nil, err
	}
	snapshot = reader.Snapshot(ctx, true)
	var array inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && r.CurrentPath == md {
			array = r
		}
	}
	mdHandle, err := handles.Pin(ctx, reader, array, false)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		action, err := os.ReadFile("/sys/class/block/md123/md/sync_action")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(string(action)) == "idle" {
			break
		}
		if time.Now().After(deadline) {
			return nil, errors.New("probe initialization timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
	results := map[string]string{}
	for _, operation := range []struct {
		name string
		args []string
	}{
		{"add", []string{"--add", mdHandle.Alias(), parts[2].Alias()}},
		{"grow", []string{"--grow", mdHandle.Alias(), "--raid-devices=3"}},
		{"fail", []string{"--manage", mdHandle.Alias(), "--fail", parts[2].Alias()}},
		{"remove", []string{"--manage", mdHandle.Alias(), "--remove", parts[2].Alias()}},
		{"recover", []string{"--add", mdHandle.Alias(), parts[2].Alias()}},
	} {
		out, err := handles.Run(ctx, "原生句柄成员实验 "+operation.name, "mdadm", operation.args...)
		if err != nil {
			return nil, err
		}
		results[operation.name] = out
	}
	scan, err := handles.Run(ctx, "只读核实活动阵列配置路径", "mdadm", "--detail", "--scan")
	if err != nil {
		return nil, err
	}
	results["scanBeforeStop"] = scan
	detail, err := handles.Run(ctx, "原生句柄详情实验", "mdadm", "--detail", mdHandle.Alias())
	if err != nil {
		return nil, err
	}
	if err = mdHandle.StopMD(ctx); err != nil {
		return nil, err
	}
	// Test metadata cleanup with exact member descriptors still held. There is
	// no fallback that drops pins then opens a mutable public device pathname.
	for i, part := range parts {
		out, err := handles.Run(ctx, "原生句柄元数据清理实验", "mdadm", "--zero-superblock", part.Alias())
		if err != nil {
			return nil, fmt.Errorf("zero member %d: %w", i, err)
		}
		results[fmt.Sprintf("zero-%d", i)] = out
	}
	handles.Close()
	after, err := configHash()
	if err != nil || after != before {
		return nil, errors.New("system configuration changed")
	}
	mdstat, err := os.ReadFile("/proc/mdstat")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(mdstat), "md123 : active") {
		return nil, errors.New("probe array remained active")
	}
	return map[string]any{"status": "passed", "scope": "actual raidexec handle executor only; task-owned root-enrolled images, not yet production writeflow integration", "members": members, "results": results, "detailBeforeStop": detail, "mdstatAfterClose": string(mdstat), "systemConfigHashBefore": before, "systemConfigHashAfter": after}, nil
}
