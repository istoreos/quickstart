package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"golang.org/x/sys/unix"
)

type processM4 struct {
	State, Start  string
	Parent, Group int
}

func processIdentityM4(pid int) (processM4, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return processM4{}, err
	}
	f := strings.Fields(string(b)[strings.LastIndex(string(b), ")")+1:])
	if len(f) < 20 {
		return processM4{}, errors.New("ROOT_POINT_PROCESS_IDENTITY_UNKNOWN")
	}
	parent, e1 := strconv.Atoi(f[1])
	group, e2 := strconv.Atoi(f[2])
	return processM4{State: f[0], Start: f[19], Parent: parent, Group: group}, errors.Join(e1, e2)
}

// One fixed signed task on the disposable COW. It never accepts an arbitrary
// process/command/target and cannot kill anything until journal + exact sealed
// child + inherited descriptors prove this owning backend's operation.
func watchRootBackendLossM4(ctx context.Context, attempt string) (map[string]any, error) {
	r := map[string]any{"kind": "owned-root-backend-loss-monitor", "productionPlanAcceptance": false}
	boot := "c314b144-f2e3-4fcf-ac96-df266564d191"
	deleting := attempt == "delete-r1"
	if deleting {
		boot = "bc9395fd-18f2-4b83-8a4b-f853efda90ea"
	}
	for path, want := range map[string]string{"/sys/class/dmi/id/product_serial": "QS-M4-POINTS-20261130", "/proc/sys/kernel/random/boot_id": boot} {
		b, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(b)) != want {
			return r, errors.New("ROOT_POINT_EXCLUSIVE_COW_REQUIRED")
		}
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.Volume.UUID != "1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3" || root.Volume.FSUUID != "6ae799ce-0133-4061-8f20-a7b9433762e4" {
		return r, errors.New("ROOT_POINT_ORIGINAL_OWNER_REQUIRED")
	}
	backend := 0
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return r, err
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if err == nil && exe == "/usr/sbin/quickstart" {
			if backend != 0 {
				return r, errors.New("ROOT_POINT_BACKEND_NOT_UNIQUE")
			}
			backend = pid
		}
	}
	if backend < 2 {
		return r, errors.New("ROOT_POINT_BACKEND_REQUIRED")
	}
	owner, err := processIdentityM4(backend)
	if err != nil {
		return r, err
	}
	canonical, err := os.Stat("/usr/sbin/quickstart")
	if err != nil {
		return r, err
	}
	actual, err := os.Stat(fmt.Sprintf("/proc/%d/exe", backend))
	if err != nil || !os.SameFile(canonical, actual) {
		return r, errors.New("ROOT_POINT_BACKEND_EXECUTABLE_CHANGED")
	}
	r["backendPid"], r["backendStartTicks"] = backend, owner.Start
	if attempt != "r1" && attempt != "r2" && attempt != "r3" && !deleting {
		return r, errors.New("ROOT_POINT_FIXED_ATTEMPT_REQUIRED")
	}
	clientKey := "m4f-root-signed-loss-20261201-" + attempt
	if deleting {
		clientKey = "m4f-root-delete-loss-20261201-r1"
	}
	key, _ := json.Marshal(clientKey)
	digest := sha256.Sum256(key)
	taskID := hex.EncodeToString(digest[:])
	r["taskId"] = taskID
	intent := false
	for ctx.Err() == nil {
		if !intent {
			b, err := os.ReadFile(ownership.RootRecoveryPath)
			if err != nil {
				return r, err
			}
			var state struct {
				Records []recovery.SystemPoint `json:"records"`
			}
			if err = json.Unmarshal(b, &state); err != nil {
				return r, err
			}
			for _, record := range state.Records {
				if !deleting && record.TaskKey != "qs-point-"+taskID || deleting && (record.Deletion == nil || record.Deletion.TaskID != taskID) {
					continue
				}
				createIntent := record.Point.State == "preparing" && record.SnapshotUUID == ""
				createKey, _ := json.Marshal("m4f-root-delete-loss-source-20261201-r1")
				createID := sha256.Sum256(createKey)
				deleteIntent := record.Deletion != nil && record.Deletion.State == "pending" && record.Point.State == "unverified" && record.SnapshotUUID != "" && record.SnapshotUUID != root.Volume.UUID && record.TaskKey == "qs-point-"+hex.EncodeToString(createID[:])
				if !deleting && !createIntent || deleting && !deleteIntent || record.FreezeState != "held" || record.Root == nil || record.Root.TaskID != root.TaskID || record.Volume != root.Volume || record.Pool != root.Pool {
					return r, errors.New("ROOT_POINT_EXPECTED_INTENT_CHANGED")
				}
				r["pointId"], intent = record.Point.ID, true
			}
			if !intent {
				select {
				case <-ctx.Done():
					return r, ctx.Err()
				case <-time.After(50 * time.Millisecond):
				}
				continue
			}
		}
		now, err := processIdentityM4(backend)
		if err != nil || now.Start != owner.Start || now.State == "Z" {
			return r, errors.New("ROOT_POINT_BACKEND_EXITED_WITHOUT_INJECTION")
		}
		processes, err := os.ReadDir("/proc")
		if err != nil {
			return r, err
		}
		for _, process := range processes {
			pid, err := strconv.Atoi(process.Name())
			if err != nil || pid < 2 {
				continue
			}
			stat, err := processIdentityM4(pid)
			if err != nil || stat.Parent != backend {
				continue
			}
			exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
			if err != nil || !strings.Contains(exe, "memfd:quickstart-root-snapshot-guard") {
				continue
			}
			if stat.Group != pid {
				return r, errors.New("ROOT_POINT_GUARD_GROUP_CHANGED")
			}
			lock, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/3", pid))
			r["guardLock"] = lock
			pinned, pe := os.Stat(fmt.Sprintf("/proc/%d/fd/3", pid))
			canonical, ce := os.Stat("/overlay/upper/etc/quickstart/storage/tasks/writer.lock")
			if err != nil || pe != nil || ce != nil || !os.SameFile(pinned, canonical) || pinned.Mode().Perm() != 0600 {
				return r, errors.New("ROOT_POINT_GUARD_LEASE_CHANGED")
			}
			var st unix.Stat_t
			if unix.Stat(fmt.Sprintf("/proc/%d/fd/3", pid), &st) != nil || st.Uid != 0 || st.Nlink != 1 {
				return r, errors.New("ROOT_POINT_GUARD_LEASE_UNTRUSTED")
			}
			r["guardLockCanonicalInodeMatched"] = true
			pv, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/4", pid))
			if err != nil || pv != "/dev/nvme0n1" {
				return r, errors.New("ROOT_POINT_GUARD_PV_CHANGED")
			}
			if err = unix.Kill(backend, unix.SIGKILL); err != nil {
				return r, err
			}
			r["backendKilled"], r["guardPid"], r["guardStartTicks"], r["guardGroup"], r["guardLock"], r["guardPV"] = true, pid, stat.Start, stat.Group, lock, pv
			for until := time.Now().Add(time.Second); time.Now().Before(until); {
				parent, e := processIdentityM4(backend)
				if os.IsNotExist(e) || e == nil && parent.State == "Z" {
					child, e := processIdentityM4(pid)
					r["guardSurvivedBackend"] = e == nil && child.Start == stat.Start && child.State != "Z"
					return r, nil
				}
				time.Sleep(time.Millisecond)
			}
			return r, errors.New("ROOT_POINT_BACKEND_EXIT_UNCONFIRMED")
		}
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return r, ctx.Err()
}
