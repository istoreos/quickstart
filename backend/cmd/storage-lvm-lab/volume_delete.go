package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

func deleteVolumePreserveSibling(ctx context.Context) (map[string]any, error) {
	result, err := volumeFile(ctx, false)
	if err != nil {
		return result, err
	}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return result, err
	}
	key, err := labsource.VerifyImage(filepath.Join(labsource.BaseDir, "m05-3d0a-signed-pool.img"))
	if err != nil {
		return result, err
	}
	poolID := ""
	for _, p := range registry.Pools {
		if p.Source.Key == key {
			poolID = p.ID
		}
	}
	var sibling ownership.Volume
	for _, v := range registry.Volumes {
		if v.PoolID == poolID && v.Purpose == "lighthost-management" && v.State == "ready" {
			sibling = v
		}
	}
	reader := inventory.New(inventory.SystemHost{})
	lv, ok := reader.Snapshot(ctx, true).Resource("lv:" + sibling.UUID)
	if sibling.UUID == "" || !ok || lv.Owner != "system" || lv.Protected || lv.ReadOnly || len(lv.Mounts) > 0 || lv.Capacity.BlockBytes == nil {
		return result, errors.New("sibling test volume not qualified")
	}
	size, err := strconv.ParseInt(*lv.Capacity.BlockBytes, 10, 64)
	if err != nil {
		return result, err
	}
	fd, err := unix.Open(lv.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return result, err
	}
	f := os.NewFile(uintptr(fd), lv.CurrentPath)
	defer f.Close()
	hash := func() (string, error) {
		if _, e := f.Seek(0, 0); e != nil {
			return "", e
		}
		h := sha256.New()
		if _, e := io.CopyN(h, f, size); e != nil {
			return "", e
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	before, err := hash()
	if err != nil {
		return result, err
	}
	deleted, deleteErr := signedVolume(ctx, "delete-docker-volume")
	result["deleteTask"] = deleted
	after, err := hash()
	if err != nil {
		return result, err
	}
	result["managementVolumeUUID"], result["managementHashBefore"], result["managementHashAfter"] = sibling.UUID, before, after
	if before != after {
		return result, errors.New("deleting Docker volume changed its sibling")
	}
	return result, deleteErr
}
