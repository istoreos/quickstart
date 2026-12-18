package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// This lab mount is only a file-preservation fixture. It does not claim that
// M06's persistent mounts or Docker consumer handoff have been implemented.
func volumeOnlineGrow(ctx context.Context) (map[string]any, error) {
	result, err := volumeFile(ctx, false)
	if err != nil {
		return result, err
	}
	raw, err := os.ReadFile(volumeFileProof)
	if err != nil {
		return result, err
	}
	var proof volumeFileRecord
	if err = json.Unmarshal(raw, &proof); err != nil {
		return result, err
	}
	reader := inventory.New(inventory.SystemHost{})
	lv, ok := reader.Snapshot(ctx, true).Resource("lv:" + proof.LVUUID)
	if !ok || lv.Owner != "system" || lv.Protected || len(lv.Mounts) > 0 {
		return result, errors.New("online lab LV not qualified")
	}
	mount := "/mnt/quickstart-m05-3d0a-volume-file"
	if _, err = command(ctx, "mount", "-t", "ext4", lv.CurrentPath, mount); err != nil {
		return result, err
	}
	unmounted := false
	defer func() {
		if !unmounted {
			command(context.Background(), "umount", mount)
		}
	}()
	grown, growErr := signedVolume(ctx, "grow-docker-filesystem")
	result["filesystemOnlyTask"] = grown
	data, err := os.ReadFile(filepath.Join(mount, "preserved-file.bin"))
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != proof.Hash {
		return result, errors.New("online grow changed file hash")
	}
	if _, err = command(ctx, "umount", mount); err != nil {
		return result, err
	}
	unmounted = true
	result["fileHashAfter"] = proof.Hash
	return result, growErr
}
