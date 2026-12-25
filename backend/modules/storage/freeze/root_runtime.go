package freeze

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

// rootLVMRuntime is private to the root guard. It does not change the host's
// LVM configuration or use a separate lock namespace. Every writable runtime
// path is tmpfs; immutable executable and library paths remain on /rom.
type rootLVMRuntime struct{ directory string }

func tmpfsDirectory(path string, sticky bool) (*os.File, error) {
	f, err := appmount.Open(path, false)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	var fs unix.Statfs_t
	if unix.Fstat(int(f.Fd()), &st) != nil || unix.Fstatfs(int(f.Fd()), &fs) != nil || fs.Type != unix.TMPFS_MAGIC || st.Uid != uint32(os.Geteuid()) || st.Mode&0022 != 0 && !(sticky && st.Mode&unix.S_ISVTX != 0) {
		f.Close()
		return nil, errors.New("ROOT_SNAPSHOT_RUNTIME_NOT_TMPFS")
	}
	return f, nil
}

func newRootLVMRuntime(parent, locks string) (*rootLVMRuntime, error) {
	p, err := tmpfsDirectory(parent, true)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	l, err := tmpfsDirectory(locks, false)
	if err != nil {
		return nil, err
	}
	defer l.Close()
	dir, err := os.MkdirTemp(parent, "quickstart-root-lvm-")
	if err != nil {
		return nil, err
	}
	r := &rootLVMRuntime{directory: dir}
	accepted := false
	defer func() {
		if !accepted {
			_ = r.close()
		}
	}()
	// No host configuration, profiles, archive, device file, hints or syslog
	// are inherited. Locks deliberately use the existing native lock directory.
	config := fmt.Sprintf(`devices { use_devicesfile=0 hints="none" }
backup { backup=0 archive=0 backup_dir="%s/backup" archive_dir="%s/archive" }
global { locking_dir="%s" use_lvmpolld=0 notify_dbus=0 thin_check_executable="/rom/usr/sbin/thin_check" }
activation { monitoring=0 }
log { syslog=0 journal=[] }
`, dir, dir, locks)
	fd, err := unix.Open(filepath.Join(dir, "lvm.conf"), unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "lvm.conf")
	_, err = f.WriteString(config)
	err = errors.Join(err, f.Close())
	if err != nil {
		return nil, err
	}
	accepted = true
	return r, nil
}

func (r *rootLVMRuntime) close() error {
	// Remove only the two objects this owner created. Unexpected output is
	// retained for investigation instead of recursively deleting runtime state.
	a := os.Remove(filepath.Join(r.directory, "lvm.conf"))
	if errors.Is(a, os.ErrNotExist) {
		a = nil
	}
	return errors.Join(a, os.Remove(r.directory))
}

func (r *rootLVMRuntime) command(ctx context.Context, args ...string) *exec.Cmd {
	// Executing musl explicitly also keeps its interpreter and dependent shared
	// objects off the root being snapshotted. This fixed loader is in OpenWrt ROM.
	argv := append([]string{"--library-path", "/rom/lib:/rom/usr/lib", "/rom/sbin/lvm"}, args...)
	cmd := exec.CommandContext(ctx, "/rom/lib/libc.so", argv...)
	cmd.Env = []string{"PATH=/rom/usr/sbin:/rom/usr/bin:/rom/sbin:/rom/bin", "LANG=C", "HOME=" + r.directory, "TMPDIR=" + r.directory, "LVM_SYSTEM_DIR=" + r.directory, "LVM_SUPPRESS_FD_WARNINGS=1"}
	cmd.Dir = r.directory
	return cmd
}

// ProbeRootSnapshotRuntime is read-only with respect to storage, and exposes
// no caller-selected command, device or path. It proves configuration isolation
// only; it neither freezes a filesystem nor advertises snapshot capability.
func ProbeRootSnapshotRuntime(ctx context.Context) (result error) {
	if os.Geteuid() != 0 {
		return errors.New("ROOT_SNAPSHOT_ROOT_REQUIRED")
	}
	for _, path := range []string{"/rom/lib", "/rom/usr/lib", "/rom/sbin"} {
		var fs unix.Statfs_t
		if unix.Statfs(path, &fs) != nil || fs.Type != unix.SQUASHFS_MAGIC || fs.Flags&unix.ST_RDONLY == 0 {
			return errors.New("ROOT_SNAPSHOT_ROM_REQUIRED")
		}
	}
	locks, err := tmpfsDirectory("/tmp/lock/lvm", false)
	if err != nil {
		return err
	}
	canonical, err := locks.Stat()
	locks.Close()
	if err != nil {
		return err
	}
	native, err := os.Stat("/var/lock/lvm")
	if err != nil || !os.SameFile(canonical, native) {
		return errors.New("ROOT_SNAPSHOT_NATIVE_LOCKS_CHANGED")
	}
	// This OpenWrt LVM/libdevmapper build uses /var/run. Runtime state and
	// device nodes must also stay accessible while the root origin is frozen.
	for _, path := range []string{"/tmp/run", "/dev"} {
		f, e := tmpfsDirectory(path, false)
		if e != nil {
			return e
		}
		f.Close()
	}
	run, err := os.Stat("/tmp/run")
	if err != nil {
		return err
	}
	nativeRun, err := os.Stat("/var/run")
	if err != nil || !os.SameFile(run, nativeRun) {
		return errors.New("ROOT_SNAPSHOT_NATIVE_RUN_CHANGED")
	}
	r, err := newRootLVMRuntime("/tmp", "/tmp/lock/lvm")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, r.close()) }()
	for _, args := range [][]string{{"lvmconfig", "--validate"}, {"lvmconfig", "--type", "current", "--valuesonly", "devices/use_devicesfile", "devices/hints", "backup/backup", "backup/archive", "global/locking_dir", "global/use_lvmpolld", "global/notify_dbus", "activation/monitoring", "log/syslog"}} {
		cmd := r.command(ctx, args...)
		out, diagnostic := &commandOutput{}, &commandOutput{}
		cmd.Stdout, cmd.Stderr = out, diagnostic
		if err = cmd.Run(); err != nil {
			return errors.New("ROOT_SNAPSHOT_RUNTIME_CONFIG_UNVERIFIED")
		}
		if len(args) > 2 {
			wanted := "0\n\"none\"\n0\n0\n\"/tmp/lock/lvm\"\n0\n0\n0\n0"
			if strings.TrimSpace(string(out.data)) != wanted {
				return errors.New("ROOT_SNAPSHOT_RUNTIME_CONFIG_CHANGED")
			}
		}
	}
	return nil
}
