package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const supervisorDir = "/etc/quickstart/storage/m05-3d0a-supervisor"

type supervisorState struct{ Image, Device, Key string }

func supervisorWorker(ctx context.Context) (map[string]any, error) {
	raw, err := os.ReadFile(supervisorDir + "/state.json")
	if err != nil {
		return nil, err
	}
	var state supervisorState
	if err = json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	key, err := labsource.Verify(filepath.Base(state.Device))
	if err != nil || key != state.Key {
		return nil, errors.New("supervisor test source changed")
	}
	if err = os.Setenv("PATH", supervisorDir+":"+os.Getenv("PATH")); err != nil {
		return nil, err
	}
	os.Setenv("QUICKSTART_LAB_READY", supervisorDir+"/ready")
	os.Setenv("QUICKSTART_LAB_RELEASE", supervisorDir+"/release")
	fd, err := unix.Open(supervisorDir+"/writer.lock", unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	lock := os.NewFile(uintptr(fd), "supervisor writer lock")
	defer lock.Close()
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, err
	}
	ctx = lease.WithLock(ctx, lock)
	reader := inventory.New(inventory.SystemHost{})
	var source inventory.Resource
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "disk" && r.CurrentPath == state.Device && r.Identity.Key == key {
			source = r
		}
	}
	if !source.Identity.Reliable || source.Filesystem != "" || source.Protected || len(source.Mounts) > 0 {
		return nil, errors.New("supervisor source not blank dedicated fixture")
	}
	check := func(context.Context) error {
		actual, e := labsource.Verify(filepath.Base(state.Device))
		if e != nil || actual != key {
			return errors.New("source changed")
		}
		return nil
	}
	bound, err := (lvm.Native{Reader: reader}).Open(ctx, source, check)
	if err != nil {
		return nil, err
	}
	defer bound.Close()
	p := ownership.Pool{ID: "supervisor", Source: ownership.Source{Key: key, Bytes: *source.Capacity.BlockBytes, Sector: "512"}, Tag: "quickstart.supervisor", VGName: "qs_supervisor_never_created", PoolName: "apps", State: "preparing"}
	return nil, bound.CreatePV(ctx, p) // intercepted by the test-only no-write binary.
}

func supervisorProbe(ctx context.Context) (map[string]any, error) {
	result := map[string]any{"kind": "fd-supervisor-fault-injection", "realPVWrite": false}
	if err := os.Mkdir(supervisorDir, 0700); err != nil {
		return result, err
	}
	binary, err := os.ReadFile("/tmp/quickstart-m05-fake-pvcreate-3d0a")
	if err != nil {
		return result, err
	}
	if err = os.WriteFile(supervisorDir+"/pvcreate", binary, 0700); err != nil {
		return result, err
	}
	image := filepath.Join(labsource.BaseDir, "m05-3d0a-supervisor.img")
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return result, err
	}
	err = f.Truncate(64 * 1024 * 1024)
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
	device, err := command(ctx, "losetup", "--find", "--show", image)
	if err != nil {
		return result, err
	}
	key, err := labsource.Verify(filepath.Base(device))
	if err != nil {
		return result, err
	}
	state := supervisorState{image, device, key}
	raw, err := json.Marshal(state)
	if err != nil {
		return result, err
	}
	if err = os.WriteFile(supervisorDir+"/state.json", raw, 0600); err != nil {
		return result, err
	}
	result["source"] = state
	defer os.WriteFile(supervisorDir+"/release", []byte("release\n"), 0600)
	worker := exec.Command(os.Args[0], "supervisor-worker")
	worker.Stdout = os.Stderr
	worker.Stderr = os.Stderr
	if err = worker.Start(); err != nil {
		return result, err
	}
	defer func() { worker.Process.Kill(); worker.Wait() }()
	var ready []byte
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		ready, err = os.ReadFile(supervisorDir + "/ready")
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	parts := strings.Fields(string(ready))
	if len(parts) != 3 {
		return result, errors.New("fake writer readiness not observed")
	}
	shellPID, err := strconv.Atoi(parts[1])
	if err != nil {
		return result, err
	}
	alias := parts[2]
	if !strings.HasPrefix(alias, "/dev/quickstart-lvm-") || filepath.Base(alias) != "pv" {
		return result, errors.New("unexpected private alias")
	}
	if err = worker.Process.Kill(); err != nil {
		return result, err
	}
	worker.Wait()
	result["workerKilled"] = true
	links := map[string]string{}
	entries, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", shellPID))
	if err != nil {
		return result, err
	}
	for _, entry := range entries {
		target, e := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", shellPID, entry.Name()))
		if e == nil {
			links[entry.Name()] = target
		}
	}
	result["supervisorFDs"] = links
	lock, err := os.OpenFile(supervisorDir+"/writer.lock", os.O_RDWR, 0)
	if err != nil {
		return result, err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err == nil {
		unix.Flock(int(lock.Fd()), unix.LOCK_UN)
		return result, errors.New("supervisor lost host lease")
	}
	result["leaseStillHeld"] = true
	held := false
	for _, target := range links {
		if target == device {
			held = true
		}
	}
	if !held {
		return result, errors.New("supervisor lost source descriptor")
	}
	if _, err = command(ctx, "losetup", "-d", device); err != nil {
		return result, err
	}
	if actual, e := labsource.Verify(filepath.Base(device)); e != nil || actual != key {
		return result, errors.New("source detached while supervisor should pin it")
	}
	result["detachDeferredWhilePinned"] = true
	if err = os.WriteFile(supervisorDir+"/release", []byte("release\n"), 0600); err != nil {
		return result, err
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		if e := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e == nil {
			unix.Flock(int(lock.Fd()), unix.LOCK_UN)
			result["leaseReleasedAfterWriterExit"] = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if result["leaseReleasedAfterWriterExit"] != true {
		return result, errors.New("supervisor did not release lease")
	}
	if _, err = os.Stat("/sys/class/block/" + filepath.Base(device) + "/loop/backing_file"); !os.IsNotExist(err) {
		return result, errors.New("test source did not detach after writer exit")
	}
	result["sourceReleasedAfterWriterExit"] = true
	if err = os.Remove(alias); err != nil {
		return result, err
	}
	if err = os.Remove(filepath.Dir(alias)); err != nil {
		return result, err
	}
	return result, nil
}
