package freeze

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// Opt-in native fault fixture, compiled into a test binary only. It accepts no
// device/command parameters and cannot run against the outer VM or user disks.
// This tests real queued block I/O on the root origin, not LVM's entire internal
// freeze/thin-pool sequence. No filesystem or LVM metadata is written.
func nativeRootCancelOwnerM4() (ownership.SandboxRoot, string, error) {
	var root ownership.SandboxRoot
	for path, want := range map[string]string{
		"/sys/class/dmi/id/product_serial":       "QS-M4-POINTS-20261130",
		"/sys/class/block/nvme0n1/device/serial": "QS-M4E-ROOT-20261130",
		"/proc/sys/kernel/random/boot_id":        "c314b144-f2e3-4fcf-ac96-df266564d191",
	} {
		b, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(b)) != want {
			return root, "", errors.New("NATIVE_ROOT_CANCEL_EXCLUSIVE_COW_REQUIRED")
		}
	}
	var fs unix.Statfs_t
	if unix.Statfs("/proc/self/exe", &fs) != nil || fs.Type != unix.TMPFS_MAGIC {
		return root, "", errors.New("NATIVE_ROOT_CANCEL_TMPFS_EXEC_REQUIRED")
	}
	owner, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || owner == nil || owner.Validate() != nil || owner.Phase != "active" || owner.Volume.UUID != "1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3" || owner.Volume.FSUUID != "6ae799ce-0133-4061-8f20-a7b9433762e4" {
		return root, "", errors.New("NATIVE_ROOT_CANCEL_OWNER_CHANGED")
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return root, "", err
	}
	actual, err := inventory.InspectRootOverlay(raw)
	if err != nil || actual.MountPoint != "/ext_overlay" {
		return root, "", errors.New("NATIVE_ROOT_CANCEL_ACTUAL_ROOT_CHANGED")
	}
	if err = ownedMapping(actual.Device, owner.Pool, owner.Volume, false); err != nil {
		return root, "", err
	}
	return *owner, actual.Device, nil
}

func nativeRootBlockedReadM4(ctx context.Context) error {
	root, device, err := nativeRootCancelOwnerM4()
	if err != nil {
		return err
	}
	fd, err := unix.Open("/dev/dm-"+strings.Split(device, ":")[1], unix.O_RDONLY|unix.O_DIRECT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var node unix.Stat_t
	if unix.Fstat(fd, &node) != nil || node.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(node.Rdev), unix.Minor(node.Rdev)) != device {
		return errors.New("NATIVE_ROOT_CANCEL_PIN_CHANGED")
	}
	buffer, err := unix.Mmap(-1, 0, 4096, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err != nil {
		return err
	}
	defer unix.Munmap(buffer)
	control, err := unix.Open("/dev/mapper/control", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(control)
	var value unix.DmIoctl
	value.Version = [3]uint32{4, 0, 0}
	value.Data_size = uint32(unsafe.Sizeof(value))
	value.Data_start = value.Data_size
	value.Flags = unix.DM_SUSPEND_FLAG | unix.DM_NOFLUSH_FLAG | unix.DM_SKIP_LOCKFS_FLAG
	suspendUUID := dmUUID(root.Pool, root.Volume)
	if os.Getenv("QS_NATIVE_ROOT_CANCEL_M4") == "worker-pool" {
		_, suspendUUID, err = nativeRootPoolM4(device, root.Pool)
		if err != nil {
			return err
		}
	}
	copy(value.Uuid[:], suspendUUID)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(control), unix.DM_DEV_SUSPEND, uintptr(unsafe.Pointer(&value)))
	if errno != 0 {
		return errno
	}
	defer ResumeOwned(device, root.Pool, root.Volume)
	ready := os.NewFile(4, "native-root-suspended")
	defer ready.Close()
	var signal [8]byte
	binary.BigEndian.PutUint64(signal[:], uint64(os.Getpid()))
	if _, err = ready.Write(signal[:]); err != nil {
		return err
	}
	// O_DIRECT and an anonymous page prevent page-cache hits from pretending
	// to reproduce the root writer's uninterruptible device wait.
	_, err = unix.Read(fd, buffer)
	return errors.Join(errors.New("NATIVE_ROOT_BLOCKED_READ_UNEXPECTEDLY_RETURNED"), err)
}

func TestNativeRootFrozenIOCancellationOwnedM4(t *testing.T) {
	mode := os.Getenv("QS_NATIVE_ROOT_CANCEL_M4")
	if mode == "" {
		t.Skip("fixed disposable VM native gate only")
	}
	m := execution.New(inventory.New(inventory.SystemHost{}), "/overlay/upper/etc/quickstart/storage/tasks")
	if mode == "worker" || mode == "worker-pool" {
		if err := m.WithInheritedHostLease(context.Background(), nativeRootBlockedReadM4); err != nil {
			t.Fatal(err)
		}
		return
	}
	if mode != "1" && mode != "pool" {
		t.Fatal("invalid native gate mode")
	}
	root, device, err := nativeRootCancelOwnerM4()
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	err = m.WithHostLease(context.Background(), func(ctx context.Context) error {
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		defer r.Close()
		defer w.Close()
		commandCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		path, err := os.Executable()
		if err != nil || filepath.Dir(path) != "/tmp/qs-m4f-snapshot-20261130" {
			return errors.New("NATIVE_ROOT_CANCEL_FIXED_EXEC_REQUIRED")
		}
		cmd := exec.CommandContext(commandCtx, path, "-test.run=^TestNativeRootFrozenIOCancellationOwnedM4$", "-test.timeout=30s")
		workerMode := "worker"
		if mode == "pool" {
			workerMode = "worker-pool"
		}
		cmd.Env = []string{"QS_NATIVE_ROOT_CANCEL_M4=" + workerMode, "PATH=/rom/usr/sbin:/rom/usr/bin:/rom/sbin:/rom/bin"}
		lease.Attach(ctx, cmd)
		cmd.ExtraFiles = append(cmd.ExtraFiles, w)
		out := &commandOutput{}
		cmd.Stdout, cmd.Stderr = out, out
		var observed atomic.Bool
		observerDone := make(chan struct{})
		go func() {
			defer close(observerDone)
			var ready [8]byte
			if _, err := io.ReadFull(r, ready[:]); err != nil {
				return
			}
			pid := int(binary.BigEndian.Uint64(ready[:]))
			for !observed.Load() && commandCtx.Err() == nil {
				if pid > 1 && nativeProcessStateM4(pid) == "D" {
					observed.Store(true)
					cancel()
					return
				}
				time.Sleep(time.Millisecond)
			}
		}()
		// Rescue bounds even the old wait-before-resume regression. The test
		// owner remains alive in this gate; worker-death has its separate gate.
		rescueDone := make(chan struct{})
		var rescue atomic.Bool
		watchdog := time.AfterFunc(10*time.Second, func() {
			rescue.Store(true)
			if mode == "pool" {
				nativeResumePoolM4(device, root.Pool)
			}
			ResumeOwned(device, root.Pool, root.Volume)
			close(rescueDone)
		})
		defer func() {
			if !watchdog.Stop() {
				<-rescueDone
			}
		}()
		defer ResumeOwned(device, root.Pool, root.Volume)
		start := time.Now()
		calls, stateAtCancel := 0, ""
		commandErr := superviseRootCommand(commandCtx, cmd, func() error {
			calls++
			if calls == 1 && cmd.Process != nil {
				stateAtCancel = nativeProcessStateM4(cmd.Process.Pid)
			}
			return ResumeRootOwned(ctx, device, root)
		})
		cancel()
		r.Close()
		<-observerDone
		elapsed := time.Since(start)
		result = map[string]any{"device": device, "scope": mode, "kernelDStateObserved": observed.Load(), "stateAfterKillBeforeResume": stateAtCancel, "cleanupCalls": calls, "seconds": elapsed.Seconds(), "rescueFired": rescue.Load(), "childReaped": cmd.ProcessState != nil, "error": fmt.Sprint(commandErr), "childOutput": string(out.data)}
		if !observed.Load() || stateAtCancel != "D" || calls != 2 || rescue.Load() || elapsed >= 5*time.Second || cmd.ProcessState == nil || !errors.Is(commandErr, context.Canceled) {
			return errors.New("NATIVE_ROOT_CANCEL_RELEASE_NOT_VERIFIED")
		}
		return ownedMapping(device, root.Pool, root.Volume, false)
	})
	if result != nil {
		raw, _ := json.Marshal(result)
		t.Log("NATIVE_ROOT_FROZEN_IO_M4 " + string(raw))
	}
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile("/root/qs-m4e-resume-preserved")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(contents)
	if hex.EncodeToString(digest[:]) != "ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1" {
		t.Fatal("original root sentinel changed")
	}
}

func nativeRootPoolM4(origin string, pool ownership.Pool) (string, string, error) {
	entries, err := os.ReadDir("/sys/dev/block/" + origin + "/slaves")
	if err != nil || len(entries) != 1 {
		return "", "", errors.New("NATIVE_ROOT_POOL_DEPENDENCY_CHANGED")
	}
	dir := "/sys/class/block/" + entries[0].Name()
	raw, err := os.ReadFile(dir + "/dm/uuid")
	wanted := "LVM-" + strings.ReplaceAll(pool.VGUUID, "-", "") + strings.ReplaceAll(pool.PoolUUID, "-", "") + "-tpool"
	if err != nil || strings.TrimSpace(string(raw)) != wanted {
		return "", "", errors.New("NATIVE_ROOT_POOL_UUID_CHANGED")
	}
	device, err := os.ReadFile(dir + "/dev")
	return strings.TrimSpace(string(device)), wanted, err
}

// Rescue code intentionally independent of the production cleanup under test.
func nativeResumePoolM4(origin string, pool ownership.Pool) error {
	_, wanted, err := nativeRootPoolM4(origin, pool)
	if err != nil {
		return err
	}
	fd, err := unix.Open("/dev/mapper/control", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var value unix.DmIoctl
	value.Version = [3]uint32{4, 0, 0}
	value.Data_size = uint32(unsafe.Sizeof(value))
	value.Data_start = value.Data_size
	copy(value.Uuid[:], wanted)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.DM_DEV_SUSPEND, uintptr(unsafe.Pointer(&value)))
	if errno != 0 {
		return errno
	}
	return nil
}

func nativeProcessStateM4(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(b)[strings.LastIndex(string(b), ")")+1:])
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
