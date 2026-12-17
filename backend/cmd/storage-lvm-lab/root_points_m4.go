package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

func readRootPointM4(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "root-point-readonly-content-probe", "productionPlanAcceptance": false}
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-POINTS-20261130" {
		return r, errors.New("ROOT_POINT_EXCLUSIVE_COW_REQUIRED")
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.Volume.FSUUID != "6ae799ce-0133-4061-8f20-a7b9433762e4" {
		return r, errors.New("ROOT_POINT_ORIGINAL_OWNER_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	err = m.WithHostLease(ctx, func(ctx context.Context) error {
		if _, err := sandboxboot.Observe(ctx, *root); err != nil {
			return err
		}
		raw, err := os.ReadFile(ownership.RootRecoveryPath)
		if err != nil {
			return err
		}
		var state struct {
			Records []recovery.SystemPoint `json:"records"`
		}
		if err = json.Unmarshal(raw, &state); err != nil {
			return err
		}
		var selected *recovery.SystemPoint
		for i := range state.Records {
			if state.Records[i].TaskKey == "qs-m4f-root-point-create-r1" {
				selected = &state.Records[i]
			}
		}
		if selected == nil || selected.Point.State != "available" || selected.SnapshotUUID == "" {
			return errors.New("ROOT_POINT_VERIFIED_RECORD_REQUIRED")
		}
		check := func(ctx context.Context) error { _, err := sandboxboot.Observe(ctx, *root); return err }
		s, err := (lvm.Native{Reader: reader}).OpenRootRecovery(ctx, *root, check, freeze.Native{Guard: "/tmp/qs-m4f-snapshot-20261130/guard"})
		if err != nil {
			return err
		}
		defer s.Close()
		var afterFile *os.File
		const afterPath = "/root/qs-m4f-after-point"
		afterFile, err = os.OpenFile(afterPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
		if err != nil {
			return err
		}
		_, err = afterFile.WriteString("owned file created after the root point\n")
		err = errors.Join(err, afterFile.Sync(), afterFile.Close())
		if err != nil {
			return err
		}
		defer func() {
			if e := os.Remove(afterPath); e != nil {
				r["fixtureCleanupError"] = e.Error()
			}
		}()
		err = s.WithReadOnlyPoint(ctx, selected.Point.ID, selected.SnapshotUUID, func(file *os.File, point inventory.Resource) (viewError error) {
			size, err := strconv.ParseUint(root.Volume.ReservationBytes, 10, 64)
			if err != nil {
				return err
			}
			if _, err = ext4info.Read(file, size, root.Volume.FSUUID); err != nil {
				return err
			}
			// Reuse SystemViews' kernel read-only/noload mount protocol; no
			// debugfs package, journal replay or filesystem repair is needed.
			dir, err := os.MkdirTemp("/tmp", "qs-root-point-read-")
			if err != nil {
				return err
			}
			defer os.Remove(dir)
			target := filepath.Join(dir, "view")
			if err = os.Mkdir(target, 0700); err != nil {
				return err
			}
			defer os.Remove(target)
			if err = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", file.Fd()), target, "ext4", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "noload"); err != nil {
				return err
			}
			defer func() { viewError = errors.Join(viewError, unix.Unmount(target, 0)) }()
			mounted, err := appmount.Open(target, false)
			if err != nil {
				return err
			}
			location, err := appmount.Location(mounted)
			var filesystem unix.Statfs_t
			if err != nil || unix.Fstatfs(int(mounted.Fd()), &filesystem) != nil || filesystem.Type != unix.EXT4_SUPER_MAGIC || filesystem.Flags&unix.ST_RDONLY == 0 || location.Target != target || location.Root != "/" || location.Device != point.Details["majorMinor"] {
				mounted.Close()
				return errors.New("ROOT_POINT_VIEW_MOUNT_CHANGED")
			}
			mounted.Close()
			parent, err := appmount.Open(filepath.Join(target, "upper/root"), false)
			if err != nil {
				return err
			}
			defer parent.Close()
			fd, err := unix.Openat(int(parent.Fd()), "qs-m4e-resume-preserved", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if err != nil {
				return err
			}
			sentinel := os.NewFile(uintptr(fd), "snapshot-sentinel")
			defer sentinel.Close()
			var metadata unix.Stat_t
			if unix.Fstat(fd, &metadata) != nil || metadata.Mode&unix.S_IFMT != unix.S_IFREG || metadata.Mode&0777 != 0640 || metadata.Uid != 0 || metadata.Gid != 0 || metadata.Size > 64*1024 {
				return errors.New("ROOT_POINT_FILE_METADATA_CHANGED")
			}
			contents, err := io.ReadAll(io.LimitReader(sentinel, 64*1024+1))
			if err != nil || len(contents) > 64*1024 {
				return errors.New("ROOT_POINT_FILE_READ_UNVERIFIED")
			}
			digest := sha256.Sum256(contents)
			if hex.EncodeToString(digest[:]) != "ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1" {
				return errors.New("ROOT_POINT_CONTENT_CHANGED")
			}
			if err = unix.Fstatat(int(parent.Fd()), "qs-m4f-after-point", &metadata, unix.AT_SYMLINK_NOFOLLOW); err != unix.ENOENT {
				return errors.New("ROOT_POINT_DID_NOT_ISOLATE_LATER_WRITES")
			}
			r["pointId"], r["snapshotUuid"], r["filesystemUuid"] = selected.Point.ID, selected.SnapshotUUID, root.Volume.FSUUID
			r["sentinelSha256"], r["fileMode"], r["fileOwner"], r["laterFileExcluded"] = hex.EncodeToString(digest[:]), "640", "0:0", true
			return nil
		})
		if err != nil {
			return err
		}
		if _, err = sandboxboot.Observe(ctx, *root); err != nil {
			return err
		}
		return nil
	})
	return r, err
}

func startRootPointM4(ctx context.Context, operation, suffix string) (map[string]any, error) {
	return startRootPointWorkerM4(ctx, operation, suffix, nil)
}

func startRootPointWorkerM4(ctx context.Context, operation, suffix string, ready *os.File) (map[string]any, error) {
	dir := "/tmp/qs-m4f-snapshot-20261130"
	parent, err := appmount.Open(dir, false)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	path, err := os.Executable()
	if err != nil || filepath.Dir(path) != dir || (filepath.Base(path) != "lab" && filepath.Base(path) != "lab-loss" && filepath.Base(path) != "lab-loss-r2" && filepath.Base(path) != "lab-loss-r3" && filepath.Base(path) != "lab-loss-r4" && filepath.Base(path) != "lab-pool-r1") {
		return nil, errors.New("ROOT_POINT_FIXED_WORKER_REQUIRED")
	}
	output, err := os.OpenFile(filepath.Join(dir, "result-"+suffix+".json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer output.Close()
	diagnostic, err := os.OpenFile(filepath.Join(dir, "error-"+suffix+".log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer diagnostic.Close()
	input, err := os.Open(os.DevNull)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	cmd := exec.Command(path, operation)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, output, diagnostic
	if ready != nil {
		cmd.ExtraFiles = []*os.File{ready}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	if err = cmd.Process.Release(); err != nil {
		return nil, err
	}
	return map[string]any{"kind": "root-point-native-worker-start", "workerPid": pid, "productionPlanAcceptance": false}, nil
}

// Fixed disposable-COW probe. No arbitrary target, guard path, task key or
// source is accepted, and this does not claim signed production acceptance.
func rootPointM4(ctx context.Context, key string) (map[string]any, error) {
	return rootPointWithAcceptanceM4(ctx, key, nil)
}

func rootPointWithAcceptanceM4(ctx context.Context, key string, accepted func() error) (map[string]any, error) {
	r := map[string]any{"kind": "root-point-native-owner-probe", "productionPlanAcceptance": false}
	for path, wanted := range map[string]string{"/sys/class/dmi/id/product_serial": "QS-M4-POINTS-20261130", "/sys/class/block/nvme0n1/device/serial": "QS-M4E-ROOT-20261130"} {
		raw, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(raw)) != wanted {
			return r, errors.New("ROOT_POINT_EXCLUSIVE_COW_REQUIRED")
		}
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return r, err
	}
	if root == nil || root.Phase != "active" || root.Volume.UUID != "1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3" || root.Volume.FSUUID != "6ae799ce-0133-4061-8f20-a7b9433762e4" {
		return r, errors.New("ROOT_POINT_ORIGINAL_OWNER_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	err = m.WithHostLease(ctx, func(ctx context.Context) error {
		if _, err := sandboxboot.Observe(ctx, *root); err != nil {
			return err
		}
		provider := recovery.NewRootSystemPoints(reader, freeze.Native{Guard: "/tmp/qs-m4f-snapshot-20261130/guard"})
		sources, err := provider.Sources(ctx, "")
		if err != nil {
			return err
		}
		if len(sources) != 1 || sources[0].Reason != "" {
			return errors.New("ROOT_POINT_SOURCE_NOT_VERIFIED")
		}
		result, err := provider.ExecutePoint(ctx, "", key, sources[0], recovery.Draft{Action: "create", Name: "F1b 根快照"}, func(id string) error {
			r["acceptedPointId"] = id
			if accepted != nil {
				return accepted()
			}
			return nil
		})
		r["result"] = result
		return err
	})
	return r, err
}

func inspectLostRootPointM4(ctx context.Context, key string) (map[string]any, error) {
	r := map[string]any{"kind": "root-point-orphan-inspection", "productionPlanAcceptance": false}
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-POINTS-20261130" {
		return r, errors.New("ROOT_POINT_EXCLUSIVE_COW_REQUIRED")
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.Volume.FSUUID != "6ae799ce-0133-4061-8f20-a7b9433762e4" {
		return r, errors.New("ROOT_POINT_ORIGINAL_OWNER_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	err = m.WithHostLease(ctx, func(ctx context.Context) error {
		raw, err := os.ReadFile(ownership.RootRecoveryPath)
		if err != nil {
			return err
		}
		var state struct {
			Records []recovery.SystemPoint `json:"records"`
		}
		if err = json.Unmarshal(raw, &state); err != nil {
			return err
		}
		var selected *recovery.SystemPoint
		for i := range state.Records {
			if state.Records[i].TaskKey == key {
				selected = &state.Records[i]
			}
		}
		if selected == nil {
			return errors.New("ROOT_POINT_ORIGINAL_INTENT_REQUIRED")
		}
		provider := recovery.NewRootSystemPoints(reader, freeze.Native{Guard: "/tmp/qs-m4f-snapshot-20261130/guard"})
		result, err := provider.ExecutePoint(ctx, "", "qs-m4f-root-point-inspect-loss-r1", recovery.Source{Owner: "system", ID: root.Volume.ID, Kind: "root_overlay"}, recovery.Draft{Action: "inspect", PointID: selected.Point.ID}, func(id string) error { r["pointId"] = id; return nil })
		r["result"] = result
		return err
	})
	return r, err
}

func monitorRootPointLossM4(ctx context.Context, attempt string) (map[string]any, error) {
	var readReady, writeReady *os.File
	var err error
	if attempt == "r4" {
		readReady, writeReady, err = os.Pipe()
		if err != nil {
			return nil, err
		}
		defer readReady.Close()
		defer writeReady.Close()
	}
	r, err := startRootPointWorkerM4(ctx, "root-point-parent-loss-"+attempt+"-owned-cow-m4", "loss-"+attempt, writeReady)
	if err != nil {
		return r, err
	}
	worker := r["workerPid"].(int)
	if readReady != nil {
		writeReady.Close()
		if err = waitRootPointAcceptanceM4(ctx, readReady); err != nil {
			return r, err
		}
		r["intentReadyBeforeProcessScan"] = true
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-tick.C:
		}
		workerStat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", worker))
		if os.IsNotExist(err) || err == nil && strings.Fields(string(workerStat)[strings.LastIndex(string(workerStat), ")")+1:])[0] == "Z" {
			return r, errors.New("ROOT_POINT_WORKER_EXITED_WITHOUT_KILL")
		}
		processes, err := os.ReadDir("/proc")
		if err != nil {
			return r, err
		}
		for _, process := range processes {
			child := process.Name()
			pid, err := strconv.Atoi(child)
			if err != nil || pid < 2 {
				continue
			}
			stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
			if err != nil {
				continue
			}
			fields := strings.Fields(string(stat)[strings.LastIndex(string(stat), ")")+1:])
			if len(fields) < 20 || fields[1] != strconv.Itoa(worker) {
				continue
			}
			exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
			if err != nil || !strings.Contains(exe, "memfd:quickstart-root-snapshot-guard") {
				continue
			}
			if len(fields) < 20 || fields[1] != strconv.Itoa(worker) || fields[2] != child {
				return r, errors.New("ROOT_POINT_CHILD_GROUP_CHANGED")
			}
			lock, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/3", pid))
			if err != nil || !strings.HasSuffix(lock, "/tasks/writer.lock") {
				return r, errors.New("ROOT_POINT_CHILD_LEASE_CHANGED")
			}
			pv, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/4", pid))
			if err != nil || pv != "/dev/nvme0n1" {
				return r, errors.New("ROOT_POINT_CHILD_PV_CHANGED")
			}
			r["guardPid"], r["guardStartTicks"], r["guardGroup"], r["guardParent"], r["guardLock"], r["guardPV"] = pid, fields[19], pid, worker, lock, pv
			if err = unix.Kill(worker, unix.SIGKILL); err != nil {
				return r, err
			}
			r["ownerKilled"] = true
			for until := time.Now().Add(time.Second); time.Now().Before(until); {
				parentStat, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", worker))
				if os.IsNotExist(e) || e == nil && strings.Fields(string(parentStat)[strings.LastIndex(string(parentStat), ")")+1:])[0] == "Z" {
					guardStat, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
					if e == nil {
						after := strings.Fields(string(guardStat)[strings.LastIndex(string(guardStat), ")")+1:])
						r["guardSurvivedOwner"] = len(after) > 19 && after[0] != "Z" && after[19] == fields[19]
					}
					break
				}
				time.Sleep(time.Millisecond)
			}
			return r, nil
		}
	}
}

// The observer cannot contend with source/base preflight: the worker signals
// only from ExecutePoint's callback, after durable intent. EOF means refusal,
// never permission to scan or kill. This pipe is lab-only, not a guard bypass.
func waitRootPointAcceptanceM4(ctx context.Context, ready *os.File) error {
	stop := context.AfterFunc(ctx, func() { ready.Close() })
	defer stop()
	var b [1]byte
	if _, err := io.ReadFull(ready, b[:]); err != nil {
		return fmt.Errorf("ROOT_POINT_ACCEPTANCE_NOT_SIGNALED: %w", err)
	}
	if b[0] != 1 {
		return errors.New("ROOT_POINT_ACCEPTANCE_SIGNAL_INVALID")
	}
	return nil
}

func inspectRootPointBatchM4(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "root-point-batch-readonly-probe", "productionPlanAcceptance": false}
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-POINTS-20261130" {
		return r, errors.New("ROOT_POINT_EXCLUSIVE_COW_REQUIRED")
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.Volume.FSUUID != "6ae799ce-0133-4061-8f20-a7b9433762e4" {
		return r, errors.New("ROOT_POINT_ORIGINAL_OWNER_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	err = m.WithHostLease(ctx, func(ctx context.Context) error {
		before, err := os.ReadFile(ownership.RootRecoveryPath)
		if err != nil {
			return err
		}
		provider := recovery.NewRootSystemPoints(reader, freeze.Native{})
		sources, err := provider.Sources(ctx, "")
		if err != nil || len(sources) != 1 || sources[0].Reason != "" {
			return errors.Join(err, errors.New("ROOT_POINT_SOURCE_NOT_VERIFIED"))
		}
		start := time.Now()
		points, err := provider.Points(ctx, "", sources[0])
		r["points"], r["listSeconds"] = points, time.Since(start).Seconds()
		if err != nil {
			return err
		}
		after, err := os.ReadFile(ownership.RootRecoveryPath)
		if err != nil {
			return err
		}
		r["journalUnchanged"] = string(before) == string(after)
		digest := sha256.Sum256(after)
		r["journalSHA256"] = hex.EncodeToString(digest[:])
		if string(before) != string(after) {
			return errors.New("ROOT_POINT_READ_CHANGED_JOURNAL")
		}
		return nil
	})
	return r, err
}
