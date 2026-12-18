package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

func fixtureDirectory(path, device string) (int, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		unix.Close(fd)
		return -1, err
	}
	if fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev))) != device {
		unix.Close(fd)
		return -1, errors.New("FIXTURE_MOUNT_MISSING: 不在目标卷内，不写入或trim宿主目录")
	}
	return fd, nil
}
func trimFixture(path, device string) (uint64, error) {
	fd, err := fixtureDirectory(path, device)
	if err != nil {
		return 0, err
	}
	defer unix.Close(fd)
	if err = unix.Syncfs(fd); err != nil {
		return 0, err
	}
	rangeBytes := [3]uint64{0, ^uint64(0), 0}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(0xc0185879) /* Linux x86_64 FITRIM: _IOWR('X',121,24) */, uintptr(unsafe.Pointer(&rangeBytes)))
	if errno != 0 {
		return 0, errno
	}
	return rangeBytes[1], nil
}

func retentionProbe(ctx context.Context, resume, holding bool) (map[string]any, error) {
	r := map[string]any{"kind": "native-retention-and-discard-fixture", "physicalHardware": false, "productionRecoveryPointCapability": false, "consistency": "fsynced test files; no application-consistency claim"}
	key, err := labsource.VerifyImage(filepath.Join(labsource.BaseDir, "m05-3d0a-purpose-layout-512.img"))
	if err != nil {
		return r, err
	}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, err
	}
	var pool ownership.Pool
	var record ownership.Volume
	for _, p := range registry.Pools {
		if p.Source.ParentKey == key && p.State == "ready" {
			pool = p
		}
	}
	for _, v := range registry.Volumes {
		if v.PoolID == pool.ID && v.Purpose == "docker" {
			if record.ID != "" {
				return r, errors.New("retention fixture ambiguous")
			}
			record = v
		}
	}
	if record.UUID == "" {
		return r, errors.New("retention fixture registered volume missing")
	}
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-browser-tasks-3d0a")
	service := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	snapshot := reader.Snapshot(ctx, true)
	lv, ok := snapshot.Resource("lv:" + record.UUID)
	if !ok || lv.Details["systemVolumeState"] != "unattached" || len(lv.Mounts) != 0 {
		return r, errors.New("retention fixture must remain unattached and unmounted")
	}
	source, ok := snapshot.Resource(snapshotIDByKey(snapshot, pool.Source.Key))
	if !ok {
		return r, errors.New("retention source missing")
	}
	if !resume {
		started, err := os.OpenFile("/etc/quickstart/storage/m05-3d0a-retention.started", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return r, err
		}
		started.Close()
	} else {
		info, e := os.Lstat("/etc/quickstart/storage/m05-3d0a-retention.started")
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return r, errors.New("retention continuation lacks trusted previous start")
		}
		r["explicitFixtureContinuation"] = true
		r["snapshotHoldingEvidence"] = "vm-retention-discard-development.json"
	}
	lock, err := os.OpenFile("/etc/quickstart/storage/lvm-browser-tasks-3d0a/writer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return r, err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return r, err
	}
	ctx = lease.WithLock(ctx, lock)
	bound, err := (lvm.Native{Reader: reader}).Open(ctx, source, func(context.Context) error {
		actual, e := labsource.VerifyImage(filepath.Join(labsource.BaseDir, "m05-3d0a-purpose-layout-512.img"))
		if e != nil || actual != key {
			return errors.New("retention source changed")
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	defer bound.Close()
	mount := "/mnt/m05-3d0a-retention"
	mounted := false
	defer func() {
		if mounted {
			_ = (ext4.System{}).Unmount(context.Background(), mount)
		}
	}()
	mountVolume := func() error {
		var e error
		lv, ok = reader.Snapshot(ctx, true).Resource("lv:" + record.UUID)
		if !ok {
			return errors.New("retention volume missing after activation")
		}
		e = (ext4.System{}).Mount(ctx, lv, mount)
		if e == nil {
			mounted = true
		}
		return e
	}
	unmount := func() error {
		if !mounted {
			return nil
		}
		current := reader.Snapshot(ctx, true)
		known, present := false, false
		for _, src := range current.Sources {
			if src.ID == "mounts" && src.ReadState == inventory.Fresh {
				known = true
			}
		}
		if !known {
			return errors.New("fixture mount facts unavailable")
		}
		for _, v := range current.Resources {
			for _, p := range v.Mounts {
				if p == mount {
					present = true
				}
			}
		}
		if !present {
			mounted = false
			return nil
		}
		if e := (ext4.System{}).Unmount(ctx, mount); e != nil {
			return e
		}
		mounted = false
		return nil
	}
	if err = mountVolume(); err != nil {
		return r, err
	}
	marker := []byte("M05 retained snapshot/discard file; no application handoff\n")
	markerPath := filepath.Join(mount, "m05-retained.txt")
	if !resume {
		file, e := os.OpenFile(markerPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return r, e
		}
		_, e = file.Write(marker)
		if e == nil {
			e = file.Sync()
		}
		file.Close()
		if e != nil {
			return r, e
		}
	} else {
		actual, e := os.ReadFile(markerPath)
		if e != nil || string(actual) != string(marker) {
			return r, errors.New("original retention marker does not match")
		}
		for _, v := range reader.Snapshot(ctx, true).Resources {
			if v.Details["vgUUID"] == pool.VGUUID && v.Details["origin"] != "" {
				return r, errors.New("previous snapshot still exists; do not replay")
			}
		}
	}
	transient := filepath.Join(mount, "m05-transient.bin")
	writeData := func() error {
		dir, e := fixtureDirectory(mount, lv.Details["majorMinor"])
		if e != nil {
			return e
		}
		defer unix.Close(dir)
		fd, e := unix.Openat(dir, "m05-transient.bin", unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
		if e != nil {
			return e
		}
		f := os.NewFile(uintptr(fd), transient)
		if e != nil {
			return e
		}
		_, e = io.CopyN(f, rand.Reader, 8*1024*1024)
		if e == nil {
			e = f.Sync()
		}
		f.Close()
		if e != nil {
			return e
		}
		return unix.Syncfs(dir)
	}
	usage := func() (inventory.Resource, uint64, error) {
		p, ok := reader.Snapshot(ctx, true).Resource("lv:" + pool.PoolUUID)
		if !ok || p.Details["thinStatusState"] != "fresh" {
			return p, 0, errors.New("retention pool metrics unknown")
		}
		n, e := strconv.ParseUint(p.Details["thinDataUsedBlocks"], 10, 64)
		return p, n, e
	}
	if holding {
		if err = writeData(); err != nil {
			return r, err
		}
		snapName := "qs_m05_retained_snapshot"
		if _, err = command(ctx, "lvcreate", "--yes", "--snapshot", "--name", snapName, "--devices", source.CurrentPath, "--nohints", pool.VGName+"/"+record.Name); err != nil {
			return r, err
		}
		beforeSnap, usedBefore, err := usage()
		if err != nil {
			return r, err
		}
		r["poolAfterSnapshot"] = beforeSnap
		_, err = service.Preflight(ctx, []lvm.Draft{{Kind: "delete-system-volume", ResourceID: lv.ID}}, true)
		if err == nil || !strings.Contains(err.Error(), "LVM_FOREIGN_OR_SNAPSHOT") {
			return r, fmt.Errorf("snapshot dependency was not refused: %v", err)
		}
		r["snapshotDeleteDenial"] = err.Error()
		if err = os.Remove(transient); err != nil {
			return r, err
		}
		trimmed, err := trimFixture(mount, lv.Details["majorMinor"])
		if err != nil {
			return r, err
		}
		shared, usedShared, err := usage()
		if err != nil {
			return r, err
		}
		r["poolAfterFileDeleteAndTrimWithSnapshot"], r["trimBytesWithSnapshot"] = shared, trimmed
		if usedShared < usedBefore {
			return r, errors.New("snapshot did not retain pre-delete mappings")
		}
		var snap inventory.Resource
		for _, v := range reader.Snapshot(ctx, true).Resources {
			if v.Kind == "lv" && v.Name == snapName && v.Details["vgUUID"] == pool.VGUUID {
				snap = v
			}
		}
		if snap.Identity.UUID == "" {
			return r, errors.New("snapshot actual UUID missing")
		}
		r["snapshotUUID"], r["snapshotProof"] = snap.Identity.UUID, "inactive thin snapshot holds real mapped data; no mounted recovery or app consistency claim"
		if _, err = command(ctx, "lvremove", "--yes", "--select", "lv_uuid="+snap.Identity.UUID+"&&vg_uuid="+pool.VGUUID, "--devices", source.CurrentPath, "--nohints", pool.VGName); err != nil {
			return r, err
		}
		if _, err = trimFixture(mount, lv.Details["majorMinor"]); err != nil {
			return r, err
		}
		dropped, usedDropped, err := usage()
		if err != nil {
			return r, err
		}
		deadline := time.Now().Add(10 * time.Second)
		for usedShared < usedDropped || usedShared-usedDropped < 120 {
			if time.Now().After(deadline) {
				return r, errors.New("snapshot mappings have not reclaimed expected test file chunks")
			}
			select {
			case <-ctx.Done():
				return r, ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
			dropped, usedDropped, err = usage()
			if err != nil {
				return r, err
			}
		}
		r["poolAfterSnapshotRemovalAndTrim"] = dropped
		if usedDropped >= usedShared {
			return r, errors.New("dropping snapshot did not release observed held blocks")
		}
	}
	changeDiscard := func(value string) error {
		current, ok := reader.Snapshot(ctx, true).Resource("lv:" + pool.PoolUUID)
		if !ok || (current.Details["discards"] != "ignore" && current.Details["discards"] != "passdown") {
			return errors.New("fixture discard policy unknown")
		}
		same := current.Details["discards"] == value
		if e := unmount(); e != nil {
			return e
		}
		if _, e := command(ctx, "lvchange", "--activate", "n", "--devices", source.CurrentPath, "--nohints", pool.VGName+"/"+record.Name); e != nil {
			return e
		}
		if _, e := command(ctx, "lvchange", "--activate", "n", "--devices", source.CurrentPath, "--nohints", pool.VGName+"/"+pool.PoolName); e != nil {
			return e
		}
		if !same {
			if _, e := command(ctx, "lvchange", "--discards", value, "--devices", source.CurrentPath, "--nohints", pool.VGName+"/"+pool.PoolName); e != nil {
				return e
			}
		}
		if _, e := command(ctx, "lvchange", "--activate", "y", "--devices", source.CurrentPath, "--nohints", pool.VGName+"/"+record.Name); e != nil {
			return e
		}
		return mountVolume()
	}
	if err = changeDiscard("ignore"); err != nil {
		return r, err
	}
	if err = writeData(); err != nil {
		return r, err
	}
	if err = os.Remove(transient); err != nil {
		return r, err
	}
	_, trimError := trimFixture(mount, lv.Details["majorMinor"])
	if trimError == nil {
		return r, errors.New("ignore discard unexpectedly accepted FITRIM")
	}
	r["discardDisabledTrimError"] = trimError.Error()
	ignored, ignoredUsed, err := usage()
	if err != nil {
		return r, err
	}
	r["discardDisabledPool"] = ignored
	_, err = service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "16777216"}}, true)
	if err == nil || !strings.Contains(err.Error(), "THIN_DISCARD_DISABLED") {
		return r, fmt.Errorf("disabled discard allocation not refused: %v", err)
	}
	r["discardDisabledAllocationDenial"] = err.Error()
	if err = changeDiscard("passdown"); err != nil {
		return r, err
	}
	if _, err = trimFixture(mount, lv.Details["majorMinor"]); err != nil {
		return r, err
	}
	restored, restoredUsed, err := usage()
	if err != nil {
		return r, err
	}
	r["restoredDiscardPool"] = restored
	if restoredUsed >= ignoredUsed {
		return r, errors.New("restored discard did not reclaim actual mappings")
	}
	actual, err := os.ReadFile(markerPath)
	if err != nil || string(actual) != string(marker) {
		return r, errors.New("retained file changed")
	}
	sum := sha256.Sum256(actual)
	proof := map[string]string{"volumeUUID": record.UUID, "fsUUID": record.FSUUID, "file": "m05-retained.txt", "sha256": hex.EncodeToString(sum[:])}
	raw, err := json.Marshal(proof)
	if err != nil {
		return r, err
	}
	if err = os.WriteFile("/etc/quickstart/storage/m05-3d0a-retention-proof.json", raw, 0600); err != nil {
		return r, err
	}
	r["fileProof"], r["snapshotRemoved"], r["discardPolicyRestored"] = proof, true, true
	if err = unmount(); err != nil {
		return r, err
	}
	r["inventoryAfter"] = reader.Snapshot(ctx, true)
	return r, nil
}
func snapshotIDByKey(s inventory.Snapshot, key string) string {
	for _, r := range s.Resources {
		if (r.Kind == "disk" || r.Kind == "partition") && r.Identity.Key == key {
			return r.ID
		}
	}
	return ""
}
