package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

func waitTask(ctx context.Context, tasks *execution.Manager, id string) (execution.Task, error) {
	for {
		t, err := tasks.Get(id)
		if err != nil {
			return t, err
		}
		if t.State != "running" && t.State != "queued" {
			if t.State != "succeeded" {
				return t, errors.New("probe production task failed")
			}
			return t, nil
		}
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
func newPressurePool(ctx context.Context, resume bool) (map[string]any, *inventory.Collector, *execution.Manager, *lvm.Service, ownership.Pool, error) {
	r := map[string]any{"kind": "production-pool-native-pressure-fixture", "physicalHardware": false, "fixtureRawWritesDestroyOnlyNewTestVolume": true}
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-lab-tasks-3d0a")
	service := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	var pool ownership.Pool
	image := filepath.Join(labsource.BaseDir, "m05-3d0a-pressure.img")
	if resume {
		key, e := labsource.VerifyImage(image)
		if e != nil {
			return r, reader, tasks, service, pool, e
		}
		registry, _, e := (ownership.Store{Path: ownership.Path}).Load()
		if e != nil {
			return r, reader, tasks, service, pool, e
		}
		for _, p := range registry.Pools {
			if p.Source.Key == key && p.State == "ready" {
				pool = p
			}
		}
		if pool.ID == "" {
			return r, reader, tasks, service, pool, errors.New("existing enrolled pressure pool not proven")
		}
		r["pool"], r["image"], r["explicitFixtureContinuation"] = pool, image, true
		return r, reader, tasks, service, pool, nil
	}
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	err = f.Truncate(256 * 1024 * 1024)
	if err == nil {
		err = f.Sync()
	}
	f.Close()
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	if err = labsource.Enroll(image); err != nil {
		return r, reader, tasks, service, pool, err
	}
	device, err := command(ctx, "losetup", "--find", "--show", "--partscan", image)
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	key, err := labsource.Verify(filepath.Base(device))
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	var source inventory.Resource
	for _, v := range reader.Snapshot(ctx, true).Resources {
		if v.CurrentPath == device && v.Kind == "disk" && v.Identity.Key == key {
			source = v
		}
	}
	if source.ID == "" || source.Protected || source.Filesystem != "" {
		return r, reader, tasks, service, pool, errors.New("new pressure source ineligible")
	}
	view, err := service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-pool", ResourceID: source.ID}}, true)
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	task, err := service.Apply(ctx, view.Plan, "m05-3d0a-pressure-pool", view.Confirmation, true, true)
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	task, err = waitTask(ctx, tasks, task.ID)
	r["poolTask"] = task
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, reader, tasks, service, pool, err
	}
	for _, p := range registry.Pools {
		if p.Source.Key == key && p.State == "ready" {
			pool = p
		}
	}
	if pool.ID == "" {
		return r, reader, tasks, service, pool, errors.New("pressure pool actual proof missing")
	}
	r["pool"], r["image"] = pool, image
	return r, reader, tasks, service, pool, nil
}

type failingThinHost struct {
	inventory.SystemHost
	fail bool
}

func (h *failingThinHost) Output(ctx context.Context, tool string, args ...string) ([]byte, error) {
	if h.fail && tool == "dmsetup" && len(args) > 0 && args[0] == "status" {
		return nil, errors.New("M05_INJECTED_MONITOR_COMMAND_FAILURE")
	}
	return h.SystemHost.Output(ctx, tool, args...)
}
func pressureProbe(ctx context.Context, resume bool) (map[string]any, error) {
	r, reader, tasks, service, p, err := newPressurePool(ctx, resume)
	if err != nil {
		return r, err
	}
	s := reader.Snapshot(ctx, true)
	pool, ok := s.Resource("lv:" + p.PoolUUID)
	if !ok || pool.Capacity.BlockBytes == nil {
		return r, errors.New("pressure pool missing")
	}
	r["initialPool"] = pool
	if !resume {
		view, err := service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: pool.ID, Purpose: "docker", Bytes: *pool.Capacity.BlockBytes}}, true)
		if err != nil {
			return r, err
		}
		task, err := service.Apply(ctx, view.Plan, "m05-3d0a-pressure-volume", view.Confirmation, true, true)
		if err != nil {
			return r, err
		}
		task, err = waitTask(ctx, tasks, task.ID)
		r["volumeTask"] = task
		if err != nil {
			return r, err
		}
	}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, err
	}
	var volume ownership.Volume
	for _, v := range registry.Volumes {
		if v.PoolID == p.ID {
			volume = v
		}
	}
	s = reader.Snapshot(ctx, true)
	lv, ok := s.Resource("lv:" + volume.UUID)
	if !ok {
		return r, errors.New("pressure volume missing")
	}
	// Every subsequent native mutation is fault-fixture activity, outside the
	// product API. Keep the host lock and native source pin throughout.
	lock, err := os.OpenFile("/etc/quickstart/storage/writer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return r, err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return r, err
	}
	ctx = lease.WithLock(ctx, lock)
	var source inventory.Resource
	for _, v := range s.Resources {
		if v.Identity.Key == p.Source.Key && v.Kind == "disk" {
			source = v
		}
	}
	bound, err := (lvm.Native{Reader: reader}).Open(ctx, source, func(context.Context) error {
		key, e := labsource.Verify(filepath.Base(source.CurrentPath))
		if e != nil || key != p.Source.Key {
			return errors.New("pressure source changed")
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	defer bound.Close()
	fd, err := unix.Open(lv.CurrentPath, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return r, err
	}
	file := os.NewFile(uintptr(fd), lv.CurrentPath)
	defer file.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return r, err
	}
	if fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != lv.Details["majorMinor"] || stat.Mode&unix.S_IFMT != unix.S_IFBLK {
		return r, errors.New("pressure LV changed")
	}
	size, err := strconv.ParseUint(*lv.Capacity.BlockBytes, 10, 64)
	if err != nil {
		return r, err
	}
	if !resume {
		zeros := make([]byte, 1024*1024)
		for offset := uint64(0); offset < size; {
			n := min(uint64(len(zeros)), size-offset)
			if _, err = file.WriteAt(zeros[:n], int64(offset)); err != nil {
				return r, err
			}
			offset += n
		}
		if err = file.Sync(); err != nil {
			return r, err
		}
		s = reader.Snapshot(ctx, true)
		pool, _ = s.Resource(pool.ID)
		r["dataFullPool"] = pool
		_, err = service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: pool.ID, Purpose: "docker", Bytes: "16777216"}}, true)
		if err == nil || !strings.Contains(err.Error(), "THIN_DATA_FULL") && !strings.Contains(err.Error(), "THIN_POOL_UNHEALTHY") {
			return r, fmt.Errorf("full pool was not refused: %v", err)
		}
		r["dataFullPreflightDenial"] = err.Error()
	} else {
		r["dataFullEvidence"] = "vm-thin-pressure-development.json"
	}
	discard := [2]uint64{0, size}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.BLKDISCARD), uintptr(unsafe.Pointer(&discard)))
	if errno != 0 {
		return r, errno
	}
	if err = file.Sync(); err != nil {
		r["postDiscardFsyncError"] = err.Error()
	}
	s = reader.Snapshot(ctx, true)
	pool, _ = s.Resource(pool.ID)
	r["afterActualDiscardPool"] = pool
	if pool.Details["thinDataUsedBlocks"] != "0" {
		return r, errors.New("actual discard did not reclaim full test LV mappings")
	}
	if pool.Details["thinMode"] != "rw" {
		if _, err = command(ctx, "lvchange", "--refresh", p.VGName+"/"+p.PoolName, "--devices", source.CurrentPath, "--nohints"); err != nil {
			return r, err
		}
		s = reader.Snapshot(ctx, true)
		pool, _ = s.Resource(pool.ID)
		r["manualFixtureRefreshAfterFull"] = pool
		if pool.Details["thinMode"] != "rw" {
			return r, errors.New("pressure fixture still unhealthy after explicit refresh")
		}
	}
	// A real command error retains last values as stale and refuses allocation.
	host := &failingThinHost{}
	faultReader := inventory.New(host)
	faultReader.Snapshot(ctx, true)
	host.fail = true
	failed := faultReader.Snapshot(ctx, true)
	old, _ := failed.Resource(pool.ID)
	r["monitorCommandFailurePool"] = old
	if old.Details["thinStatusState"] != "stale" {
		return r, errors.New("monitor failure lost stale distinction")
	}
	faultTasks := execution.New(faultReader, "/etc/quickstart/storage/lvm-lab-tasks-3d0a")
	faultService := lvm.New(faultReader, faultTasks, lvm.Native{Reader: faultReader}, ownership.Store{Path: ownership.Path})
	_, err = faultService.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: pool.ID, Purpose: "docker", Bytes: "16777216"}}, true)
	if err == nil || !strings.Contains(err.Error(), "THIN_MONITOR_UNKNOWN") {
		return r, fmt.Errorf("monitor failure not refused: %v", err)
	}
	r["monitorFailurePreflightDenial"] = err.Error()
	// Unmapped kernel thin IDs consume real metadata in this isolated pool.
	// Stop at the kernel watermark, not exhaustion; remove exactly our IDs.
	ids := []int{}
	cleanup := func() error {
		for _, id := range ids {
			if _, e := command(ctx, "dmsetup", "message", pool.Details["dmName"], "0", "delete", fmt.Sprint(id)); e != nil {
				return e
			}
		}
		ids = nil
		return nil
	}
	defer func() {
		if len(ids) > 0 {
			_ = cleanup()
		}
	}()
	lowReached := false
	for id := 100000; id < 112000; id++ {
		if _, err = command(ctx, "dmsetup", "message", pool.Details["dmName"], "0", "create_thin", fmt.Sprint(id)); err != nil {
			return r, err
		}
		ids = append(ids, id)
		if len(ids)%64 != 0 {
			continue
		}
		s = reader.Snapshot(ctx, true)
		current, _ := s.Resource(pool.ID)
		used, _ := strconv.ParseUint(current.Details["thinMetadataUsedBlocks"], 10, 64)
		total, _ := strconv.ParseUint(current.Details["thinMetadataTotalBlocks"], 10, 64)
		low, _ := strconv.ParseUint(current.Details["thinMetadataLowWatermark"], 10, 64)
		if total > 0 && used < total && total-used <= low {
			pool = current
			lowReached = true
			break
		}
	}
	r["metadataProbeThinIDsCreated"], r["metadataLowPool"] = len(ids), pool
	if !lowReached {
		return r, errors.New("bounded metadata stress did not reach kernel watermark")
	}
	_, err = service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: pool.ID, Purpose: "docker", Bytes: "16777216"}}, true)
	if err == nil || !strings.Contains(err.Error(), "THIN_METADATA_LOW") {
		return r, fmt.Errorf("low metadata not refused: %v", err)
	}
	r["metadataLowPreflightDenial"] = err.Error()
	if err = cleanup(); err != nil {
		return r, err
	}
	r["metadataProbeIDsRemoved"] = true
	// Consume only this disposable pool's maintenance reserve. This is a fault
	// fixture, never exposed as a product operation or an automatic extension.
	if _, err = command(ctx, "lvextend", "--yes", "--extents", "+100%FREE", p.VGName+"/"+p.PoolName, "--devices", source.CurrentPath, "--nohints"); err != nil {
		return r, err
	}
	s = reader.Snapshot(ctx, true)
	pool, _ = s.Resource(pool.ID)
	vg, _ := s.Resource("vg:" + p.VGUUID)
	r["reserveConsumedPool"], r["reserveConsumedVG"] = pool, vg
	_, err = service.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: pool.ID, Purpose: "docker", Bytes: "16777216"}}, true)
	if err == nil || !strings.Contains(err.Error(), "LVM_VG_RESERVE_LOW") {
		return r, fmt.Errorf("maintenance reserve not refused: %v", err)
	}
	r["vgReservePreflightDenial"] = err.Error()
	r["finalInventory"] = reader.Snapshot(ctx, true)
	return r, nil
}
