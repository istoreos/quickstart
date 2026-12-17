package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func signedPool(ctx context.Context) (map[string]any, error) {
	result := map[string]any{"kind": "production-signed-plan", "physicalHardware": false}
	image := filepath.Join(labsource.BaseDir, "m05-3d0a-signed-pool.img")
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return result, err
	}
	err = f.Truncate(1024 * 1024 * 1024)
	if err == nil {
		err = f.Sync()
	}
	f.Close()
	if err != nil {
		return result, err
	}
	if err = labsource.Enroll(image); err != nil {
		return result, err
	}
	device, err := command(ctx, "losetup", "--find", "--show", "--partscan", image)
	if err != nil {
		return result, err
	}
	key, err := labsource.Verify(filepath.Base(device))
	if err != nil {
		return result, err
	}
	reader := inventory.New(inventory.SystemHost{})
	var source inventory.Resource
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "disk" && r.CurrentPath == device {
			source = r
		}
	}
	if !source.Identity.Reliable || source.Identity.Key != key || source.Protected || source.ReadOnly || source.Filesystem != "" || len(source.Mounts) > 0 || !strings.HasPrefix(key, "test-image:") {
		return result, errors.New("new signed-plan fixture not eligible")
	}
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-lab-tasks-3d0a")
	service := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	preview, err := service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-pool", ResourceID: source.ID}}, true)
	if err != nil {
		return result, err
	}
	result["preview"], result["image"] = preview, image
	keyID := "m05-3d0a-create-signed-pool"
	task, err := service.Apply(ctx, preview.Plan, keyID, preview.Confirmation, true, true)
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
		return result, errors.New("signed pool task failed; preserve actual task and source")
	}
	replayed, err := service.Apply(ctx, preview.Plan, keyID, preview.Confirmation, true, true)
	if err != nil {
		return result, err
	}
	if replayed.ID != task.ID {
		return result, errors.New("idempotent task mismatch")
	}
	result["sameTaskOnReplay"] = true
	return result, nil
}
