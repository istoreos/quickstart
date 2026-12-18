package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type volumeFileRecord struct{ LVUUID, FSUUID, Hash string }

const volumeFileProof = "/etc/quickstart/storage/m05-3d0a-volume-file.json"

func volumeFile(ctx context.Context, prepare bool) (map[string]any, error) {
	result := map[string]any{"kind": "lab-file-preservation", "physicalHardware": false}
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
		if p.Source.Key == key && p.State == "ready" {
			poolID = p.ID
		}
	}
	var v ownership.Volume
	for _, candidate := range registry.Volumes {
		if candidate.PoolID == poolID && candidate.Purpose == "docker" {
			if v.ID != "" {
				return result, errors.New("ambiguous file probe volume")
			}
			v = candidate
		}
	}
	if v.UUID == "" {
		return result, errors.New("registered Docker test volume missing")
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	lv, ok := snapshot.Resource("lv:" + v.UUID)
	if !ok || lv.Owner != "system" || lv.Protected || len(lv.Mounts) > 0 {
		return result, errors.New("file probe LV not qualified")
	}
	var fs inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
			fs = r
		}
	}
	if fs.Identity.UUID != v.FSUUID || !fs.Identity.Reliable || fs.Details["ext4GeometryState"] != "fresh" || len(fs.Mounts) > 0 {
		return result, errors.New("file probe filesystem not verified")
	}
	mount := "/mnt/quickstart-m05-3d0a-volume-file"
	if err = os.Mkdir(mount, 0700); err != nil && !os.IsExist(err) {
		return result, err
	}
	info, err := os.Lstat(mount)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
		return result, errors.New("file probe mount directory not exclusive")
	}
	if _, err = command(ctx, "mount", "-t", "ext4", lv.CurrentPath, mount); err != nil {
		return result, err
	}
	unmounted := false
	defer func() {
		if !unmounted {
			command(context.Background(), "umount", mount)
		}
	}()
	path := filepath.Join(mount, "preserved-file.bin")
	var record volumeFileRecord
	if prepare {
		if _, e := os.Lstat(volumeFileProof); !os.IsNotExist(e) {
			return result, errors.New("existing file evidence will not be overwritten")
		}
		data := make([]byte, 64*1024)
		if _, err = rand.Read(data); err != nil {
			return result, err
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return result, e
		}
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		f.Close()
		if err != nil {
			return result, err
		}
		sum := sha256.Sum256(data)
		record = volumeFileRecord{v.UUID, v.FSUUID, hex.EncodeToString(sum[:])}
		raw, e := json.Marshal(record)
		if e != nil {
			return result, e
		}
		proof, e := os.OpenFile(volumeFileProof, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return result, e
		}
		_, err = proof.Write(raw)
		if err == nil {
			err = proof.Sync()
		}
		proof.Close()
		if err != nil {
			return result, err
		}
	} else {
		raw, e := os.ReadFile(volumeFileProof)
		if e != nil {
			return result, e
		}
		if e = json.Unmarshal(raw, &record); e != nil {
			return result, e
		}
		if record.LVUUID != v.UUID || record.FSUUID != v.FSUUID {
			return result, errors.New("file proof refers to another volume")
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != record.Hash {
		return result, errors.New("file hash changed")
	}
	if _, err = command(ctx, "umount", mount); err != nil {
		return result, err
	}
	unmounted = true
	result["proof"], result["lvBlockBytes"], result["filesystemBytes"] = record, lv.Capacity.BlockBytes, fs.Capacity.FilesystemBytes
	return result, nil
}
