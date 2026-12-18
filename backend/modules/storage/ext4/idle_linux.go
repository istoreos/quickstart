package ext4

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

// IdleChecker is mandatory for the disk editor, independent of LVM tooling.
// Old mount-only and owner workflows keep their existing contracts.
type IdleChecker interface {
	CheckIdle(context.Context, []inventory.Resource, bool) error
}

func processGone(err error) bool { return os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) }

// EINVAL can occur while exit releases nsproxy, before the PID disappears.
// Only confirmed disappearance or zombie/dead state can release this blocker.
func releasedProcess(base string, err error) bool {
	if processGone(err) {
		return true
	}
	if !errors.Is(err, syscall.EINVAL) {
		return false
	}
	for attempt := 0; attempt < 4; attempt++ {
		raw, e := os.ReadFile(filepath.Join(base, "status"))
		if processGone(e) {
			return true
		}
		if e != nil {
			return false
		}
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) > 1 && f[0] == "State:" && (f[1] == "Z" || f[1] == "X" || f[1] == "x") {
				return true
			}
		}
		if attempt < 3 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	return false
}

func deviceKey(dev uint64) string {
	return fmt.Sprintf("%d:%d", unix.Major(dev), unix.Minor(dev))
}

// Capture identity before scanning handles: short-lived probes may exit before
// the caller can inspect /proc. Never read cmdline, environment or file paths.
type processIdentity struct{ pid, name, parent, start string }

func readProcessIdentity(base, pid string) processIdentity {
	id := processIdentity{pid: pid}
	raw, err := os.ReadFile(filepath.Join(base, "stat"))
	if err != nil {
		return id
	}
	s := string(raw)
	a, b := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if a < 0 || b <= a || strings.TrimSpace(s[:a]) != pid {
		return id
	}
	f := strings.Fields(s[b+1:]) // starts at field 3; starttime is field 22.
	if len(f) < 20 {
		return id
	}
	if _, err := strconv.ParseUint(f[1], 10, 32); err != nil {
		return id
	}
	if _, err := strconv.ParseUint(f[19], 10, 64); err != nil {
		return id
	}
	id.name, id.parent, id.start = s[a+1:b], f[1], f[19]
	return id
}

func processBusy(root string, id processIdentity, kind, device string) error {
	parent := processIdentity{}
	// A reused PID must not acquire the new process's parent attribution.
	current := readProcessIdentity(filepath.Join(root, id.pid), id.pid)
	if id.start != "" && current.start == id.start {
		parent = readProcessIdentity(filepath.Join(root, id.parent), id.parent)
	}
	return fmt.Errorf("PROCESS_BUSY: 进程 %s 正在使用所选来源，请先停止使用后重试 (comm=%s start=%s ppid=%s parent=%s parentStart=%s use=%s device=%s)", id.pid, strconv.Quote(id.name), id.start, id.parent, strconv.Quote(parent.name), parent.start, kind, device)
}

func (System) CheckIdle(ctx context.Context, resources []inventory.Resource, allowMounts bool) error {
	release, err := blockprobe.Idle(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err := checkProcIdle(ctx, "/proc", resources, allowMounts); err != nil || allowMounts {
		return err
	}
	// Kernel claims also detect mounts in a pinned namespace with no live PID.
	// Protected parents may contain the running root filesystem; only the
	// explicitly selected partitions are claimed there.
	for _, r := range resources {
		if r.Kind != "partition" && !((r.Kind == "disk" || r.Kind == "md") && !r.Protected && r.PartitionTable == "") {
			continue
		}
		fd, err := unix.Open(r.CurrentPath, unix.O_RDONLY|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("KERNEL_USE_UNVERIFIED: 内核占用检查未通过 %s: %w", r.CurrentPath, err)
		}
		var st unix.Stat_t
		err = unix.Fstat(fd, &st)
		unix.Close(fd)
		if err != nil {
			return fmt.Errorf("OCCUPANCY_UNKNOWN: %w", err)
		}
		if st.Mode&unix.S_IFMT != unix.S_IFBLK || deviceKey(uint64(st.Rdev)) != r.Details["majorMinor"] {
			return errors.New("SOURCE_DEVICE_CHANGED")
		}
	}
	return nil
}

// Read every live process, including other mount namespaces and open raw block
// handles. Permission errors are unknown, never evidence that a disk is idle.
// This is repeated before writes; it is not a promise to lock out arbitrary
// privileged software on the host for the lifetime of an editing session.
func checkProcIdle(ctx context.Context, root string, resources []inventory.Resource, allowMounts bool) error {
	keys := map[string]bool{}
	for _, r := range resources {
		if r.Kind == "filesystem" || r.Kind == "unallocated-range" {
			continue
		}
		key := r.Details["majorMinor"]
		if key == "" {
			return errors.New("OCCUPANCY_UNKNOWN: 缺少内核设备身份")
		}
		keys[key] = true
	}
	pids, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("OCCUPANCY_UNKNOWN: %w", err)
	}
	count := 0
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := strconv.ParseUint(pid.Name(), 10, 32); err != nil {
			continue
		}
		base := filepath.Join(root, pid.Name())
		identity := readProcessIdentity(base, pid.Name())
		raw, err := os.ReadFile(filepath.Join(base, "mountinfo"))
		if releasedProcess(base, err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("OCCUPANCY_UNKNOWN: 无法核对进程 %s 挂载：%w", pid.Name(), err)
		}
		count++
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if line == "" {
				continue
			} // kernel threads have no mount namespace.
			f := strings.Fields(line)
			if len(f) < 10 || !strings.Contains(line, " - ") {
				return errors.New("OCCUPANCY_UNKNOWN: 挂载记录不完整")
			}
			if keys[f[2]] && !allowMounts {
				return fmt.Errorf("NAMESPACE_MOUNTED: 进程 %s 的命名空间仍有挂载", pid.Name())
			}
		}
		check := func(path string) error {
			info, err := os.Stat(path)
			if processGone(err) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("OCCUPANCY_UNKNOWN: 无法核对进程 %s 文件句柄", pid.Name())
			}
			st, ok := info.Sys().(*syscall.Stat_t)
			if !ok {
				return errors.New("OCCUPANCY_UNKNOWN: 文件句柄设备信息不可用")
			}
			if info.Mode()&os.ModeDevice != 0 && info.Mode()&os.ModeCharDevice == 0 && keys[deviceKey(st.Rdev)] {
				return processBusy(root, identity, "raw-block/"+filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), deviceKey(st.Rdev))
			}
			if keys[deviceKey(st.Dev)] {
				return processBusy(root, identity, "filesystem/"+filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), deviceKey(st.Dev))
			}
			return nil
		}
		for _, name := range []string{"cwd", "root", "exe"} {
			if err := check(filepath.Join(base, name)); err != nil {
				return err
			}
		}
		fds, err := os.ReadDir(filepath.Join(base, "fd"))
		if err != nil && !processGone(err) {
			return errors.New("OCCUPANCY_UNKNOWN: 无法完整检查打开文件")
		}
		for _, fd := range fds {
			if err := check(filepath.Join(base, "fd", fd.Name())); err != nil {
				return err
			}
		}
		maps, err := os.ReadFile(filepath.Join(base, "maps"))
		if err != nil && !processGone(err) {
			return errors.New("OCCUPANCY_UNKNOWN: 无法检查内存映射文件")
		}
		for _, line := range strings.Split(string(maps), "\n") {
			f := strings.Fields(line)
			if len(f) < 5 {
				continue
			}
			dev := strings.Split(f[3], ":")
			if len(dev) != 2 {
				return errors.New("OCCUPANCY_UNKNOWN: 内存映射设备无效")
			}
			a, e1 := strconv.ParseUint(dev[0], 16, 32)
			b, e2 := strconv.ParseUint(dev[1], 16, 32)
			if e1 != nil || e2 != nil {
				return errors.New("OCCUPANCY_UNKNOWN: 内存映射设备无效")
			}
			if key := fmt.Sprintf("%d:%d", a, b); keys[key] {
				return processBusy(root, identity, "mapping", key)
			}
		}
	}
	if count == 0 {
		return errors.New("OCCUPANCY_UNKNOWN: 无法读取进程使用证据")
	}
	return nil
}
