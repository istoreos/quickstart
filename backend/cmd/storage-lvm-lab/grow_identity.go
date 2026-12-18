package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/lvmguard"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

func growIdentityProbe(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "native-lvm-uuid-and-vg-lock-fault-probe", "productionPlanAcceptance": false, "physicalHardware": false, "temporaryVolumesHaveNoApplicationData": true}
	reader := inventory.New(inventory.SystemHost{})
	image := filepath.Join(labsource.BaseDir, "m05-3d0a-purpose-layout-512.img")
	key, err := labsource.VerifyImage(image)
	if err != nil {
		return r, err
	}
	registry, original, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, err
	}
	var pool ownership.Pool
	for _, p := range registry.Pools {
		if p.Source.ParentKey == key && p.State == "ready" {
			pool = p
		}
	}
	if pool.ID == "" {
		return r, errors.New("owned enrolled purpose pool missing")
	}
	s := reader.Snapshot(ctx, true)
	var source, sibling inventory.Resource
	for _, v := range s.Resources {
		if v.Kind == "partition" && v.Identity.Key == pool.Source.Key {
			source = v
		}
		if v.Kind == "lv" && v.Details["systemPoolID"] == pool.ID && v.Details["systemVolumePurpose"] == "docker" {
			sibling = v
		}
	}
	if source.ID == "" || sibling.ID == "" || sibling.Capacity.BlockBytes == nil || *sibling.Capacity.BlockBytes != "67108864" || len(sibling.Mounts) != 0 {
		return r, errors.New("identity probe requires original unmounted64MiB test sibling")
	}
	before, err := hashRange(sibling.CurrentPath, 0, 64*1024*1024)
	if err != nil {
		return r, err
	}
	r["siblingHashBefore"] = before
	lock, err := os.OpenFile("/etc/quickstart/storage/lvm-browser-tasks-3d0a/writer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return r, err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return r, err
	}
	ctx = lease.WithLock(ctx, lock)
	baseCheck := func(context.Context) error {
		actual, e := labsource.VerifyImage(image)
		if e != nil || actual != pool.Source.ParentKey {
			return errors.New("identity probe source changed")
		}
		return nil
	}
	name := "qs_m05_uuid_probe"
	held := name + "_held"
	create := func() error {
		_, e := command(ctx, "lvcreate", "--yes", "--type", "thin", "--virtualsize", "64m", "--thinpool", pool.PoolName, "--name", name, "--addtag", pool.Tag, "--monitor", "n", "--devices", source.CurrentPath, "--nohints", pool.VGName)
		return e
	}
	find := func(name string) (inventory.Resource, error) {
		for _, v := range reader.Snapshot(ctx, true).Resources {
			if v.Kind == "lv" && v.Name == name && v.Details["vgUUID"] == pool.VGUUID {
				return v, nil
			}
		}
		return inventory.Resource{}, errors.New("native test LV not observed")
	}
	rename := func(old, next string) error {
		_, e := command(ctx, "lvrename", "--devices", source.CurrentPath, "--nohints", pool.VGName, old, next)
		return e
	}
	remove := func(v inventory.Resource) error {
		_, e := command(ctx, "lvremove", "--yes", "--select", "lv_uuid="+v.Identity.UUID+"&&vg_uuid="+pool.VGUUID, "--devices", source.CurrentPath, "--nohints", pool.VGName)
		return e
	}
	if err = create(); err != nil {
		return r, err
	}
	first, err := find(name)
	if err != nil {
		return r, err
	}
	v := ownership.Volume{ID: "m05_uuid_probe", PoolID: pool.ID, Name: name, UUID: first.Identity.UUID, State: "ready", ReservationBytes: "67108864", Purpose: "docker", FSUUID: "00000000-0000-4000-8000-000000000505"}
	if err = rename(name, held); err != nil {
		return r, err
	}
	if err = create(); err != nil {
		return r, err
	}
	replacement, err := find(name)
	if err != nil {
		return r, err
	}
	session, err := (lvm.Native{Reader: reader}).Open(ctx, source, baseCheck)
	if err != nil {
		return r, err
	}
	err = session.GrowVolume(ctx, pool, v, 68*1024*1024)
	session.Close()
	r["sameNameReplacementDenial"] = fmt.Sprint(err)
	if err == nil || !strings.Contains(err.Error(), "LVM_GROW_IDENTITY_CHANGED") {
		return r, errors.New("same-name replacement was not refused under VG lock")
	}
	firstAfter, err := find(held)
	if err != nil {
		return r, err
	}
	secondAfter, err := find(name)
	if err != nil {
		return r, err
	}
	if *firstAfter.Capacity.BlockBytes != "67108864" || *secondAfter.Capacity.BlockBytes != "67108864" || firstAfter.Identity.UUID != v.UUID || secondAfter.Identity.UUID != replacement.Identity.UUID {
		return r, errors.New("wrong native volume changed")
	}
	r["bothSizesUnchangedOnRefusal"] = true
	if err = remove(replacement); err != nil {
		return r, err
	}
	if err = rename(held, name); err != nil {
		return r, err
	}
	dir, err := lvmguard.Directory(ctx, inventory.SystemHost{})
	if err != nil {
		return r, err
	}
	heldChecks := 0
	blockedRename := false
	check := func(ctx context.Context) error {
		if err := baseCheck(ctx); err != nil {
			return err
		}
		fd, err := unix.Open(filepath.Join(dir, "V_"+pool.VGName), unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil
		}
		defer unix.Close(fd)
		if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err == nil {
			unix.Flock(fd, unix.LOCK_UN)
			return nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return err
		}
		heldChecks++
		if heldChecks != 2 {
			return nil
		}
		// Second callback is after the UUID report, immediately before dispatch.
		short, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(short, "lvrename", "--devices", source.CurrentPath, "--nohints", pool.VGName, name, name+"_escape")
		raw, renameErr := cmd.CombinedOutput()
		if renameErr == nil || short.Err() != context.DeadlineExceeded {
			return fmt.Errorf("normal LVM rename did not block behind native VG lock: %v %s", renameErr, raw)
		}
		blockedRename = true
		return nil
	}
	session, err = (lvm.Native{Reader: reader}).Open(ctx, source, check)
	if err != nil {
		return r, err
	}
	err = session.GrowVolume(ctx, pool, v, 68*1024*1024)
	session.Close()
	if err != nil {
		return r, err
	}
	grown, err := find(name)
	if err != nil {
		return r, err
	}
	if !blockedRename || grown.Identity.UUID != v.UUID || *grown.Capacity.BlockBytes != "71303168" {
		return r, errors.New("locked UUID growth or external rename exclusion not observed")
	}
	r["normalExternalRenameBlockedAfterUUIDRead"], r["actualGrowthBytes"], r["actualLVUUID"] = true, *grown.Capacity.BlockBytes, grown.Identity.UUID
	if err = remove(grown); err != nil {
		return r, err
	}
	if _, err = find(name); err == nil {
		return r, errors.New("temporary native grow fixture not removed")
	}
	_, afterRegistry, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, err
	}
	if string(original) != string(afterRegistry) {
		return r, errors.New("adapter test modified production ownership registry")
	}
	after, err := hashRange(sibling.CurrentPath, 0, 64*1024*1024)
	if err != nil {
		return r, err
	}
	r["siblingHashAfter"] = after
	if before != after {
		return r, errors.New("native grow touched registered sibling")
	}
	r["temporaryNativeVolumesRemoved"], r["ownershipRegistryUnchanged"] = true, true
	return r, nil
}
