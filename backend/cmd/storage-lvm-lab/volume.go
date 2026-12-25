package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func signedVolume(ctx context.Context, kind string) (map[string]any, error) {
	result := map[string]any{"kind": "production-signed-volume-plan", "physicalHardware": false}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return result, err
	}
	image := "m05-3d0a-signed-pool.img"
	fourK := kind == "create-4k-docker-volume"
	if fourK {
		image = "m05-3d0a-purpose-layout-4k.img"
	}
	key, err := labsource.VerifyImage(filepath.Join(labsource.BaseDir, image))
	if err != nil {
		return result, err
	}
	var pool ownership.Pool
	for _, p := range registry.Pools {
		if (p.Source.Key == key || fourK && p.Source.ParentKey == key) && p.State == "ready" {
			pool = p
		}
	}
	if pool.ID == "" {
		return result, errors.New("signed test pool proof missing")
	}
	draft := lvm.Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "67108864"}
	if kind == "create-lighthost-management-volume" || kind == "grow-lighthost-management-volume" {
		draft.Purpose = "lighthost-management"
	}
	creation := kind == "create-docker-volume" || kind == "create-lighthost-management-volume" || fourK
	if !creation {
		var volume ownership.Volume
		for _, v := range registry.Volumes {
			if v.PoolID == pool.ID && v.Purpose == draft.Purpose {
				if volume.ID != "" {
					return result, errors.New("ambiguous test volume")
				}
				volume = v
			}
		}
		if volume.UUID == "" {
			return result, errors.New("registered test volume missing")
		}
		draft = lvm.Draft{Kind: "grow-system-volume", ResourceID: "lv:" + volume.UUID, Bytes: "134217728"}
		if kind == "delete-docker-volume" {
			draft.Kind = "delete-system-volume"
			draft.Bytes = ""
		}
		if kind == "grow-docker-filesystem" {
			draft.Kind = "grow-system-filesystem"
			draft.Bytes = ""
		}
		if kind == "finish-docker-volume" {
			draft.Kind = "finish-system-volume"
			draft.Bytes = ""
		}
	} else {
		for _, v := range registry.Volumes {
			if v.PoolID == pool.ID && v.Purpose == draft.Purpose {
				return result, errors.New("test volume already has a record; inspect original task")
			}
		}
	}
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-lab-tasks-3d0a")
	service := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	preview, err := service.Preflight(ctx, []lvm.Draft{draft}, true)
	if err != nil {
		return result, err
	}
	result["preview"] = preview
	task, err := service.Apply(ctx, preview.Plan, "m05-3d0a-"+kind+"-1", preview.Confirmation, true, true)
	if err != nil {
		return result, err
	}
	for {
		task, err = tasks.Get(task.ID)
		if err != nil {
			return result, err
		}
		if task.State != "queued" && task.State != "running" {
			break
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	result["task"], result["inventoryAfter"] = task, reader.Snapshot(ctx, true)
	if task.State != "succeeded" {
		return result, errors.New("signed volume task failed; preserve source, registry and journal")
	}
	return result, nil
}
