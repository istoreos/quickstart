package freeze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const RootLVMProtocol = "quickstart-root-lvm-snapshot-guard-v1"

type RootSnapshotRequest struct {
	SnapshotRequest
	Root ownership.SandboxRoot `json:"root"`
}

func (r RootSnapshotRequest) validate() error {
	if err := r.SnapshotRequest.validate(); err != nil {
		return err
	}
	if r.Root.Validate() != nil || r.Root.Phase != "active" || r.Root.Pool != r.Pool || r.Root.Volume != r.Volume {
		return errors.New("ROOT_SNAPSHOT_SCOPE_INVALID")
	}
	return nil
}

// A sealed executable cannot fault in code from the root origin during freeze.
// No writable filesystem copy or caller-selected command is left behind.
func sealedGuard(path string) (*os.File, error) {
	parent, err := appmount.Open(filepath.Dir(path), false)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	fd, err := unix.Openat(int(parent.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	source := os.NewFile(uintptr(fd), path)
	defer source.Close()
	var before, after unix.Stat_t
	if unix.Fstat(fd, &before) != nil || before.Uid != uint32(os.Geteuid()) || before.Mode&unix.S_IFMT != unix.S_IFREG || before.Mode&0022 != 0 || before.Mode&0100 == 0 || before.Size < 1 || before.Size > 64<<20 {
		return nil, errors.New("ROOT_SNAPSHOT_GUARD_UNTRUSTED")
	}
	sealed, err := unix.MemfdCreate("quickstart-root-snapshot-guard", unix.MFD_ALLOW_SEALING|unix.MFD_CLOEXEC|unix.MFD_EXEC)
	if errors.Is(err, unix.EINVAL) {
		// Kernels predating the explicit executable flag reject it. The older
		// memfd path must still pass the actual exec and mandatory seal checks;
		// never fall back to a mutable file on the root filesystem.
		sealed, err = unix.MemfdCreate("quickstart-root-snapshot-guard", unix.MFD_ALLOW_SEALING|unix.MFD_CLOEXEC)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(sealed), "root-snapshot-guard")
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	if _, err = io.CopyN(f, source, before.Size); err != nil {
		return nil, err
	}
	if unix.Fstat(fd, &after) != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Size != after.Size || before.Ctim != after.Ctim {
		return nil, errors.New("ROOT_SNAPSHOT_GUARD_CHANGED")
	}
	if _, err = unix.FcntlInt(f.Fd(), unix.F_ADD_SEALS, unix.F_SEAL_WRITE|unix.F_SEAL_GROW|unix.F_SEAL_SHRINK|unix.F_SEAL_SEAL); err != nil {
		return nil, err
	}
	ok = true
	return f, nil
}

func (n Native) RootLVMAvailable(ctx context.Context) error {
	return n.available(ctx, "recovery-root-lvm-version", RootLVMProtocol)
}

func (n Native) RootSnapshot(ctx context.Context, r RootSnapshotRequest, pv, parent *os.File) error {
	if !lease.Held(ctx) || pv == nil {
		return errors.New("ROOT_SNAPSHOT_HOST_LEASE_REQUIRED")
	}
	if err := r.validate(); err != nil {
		return err
	}
	if err := n.RootLVMAvailable(ctx); err != nil {
		return err
	}
	return n.runRootGuard(ctx, "recovery-root-lvm-snapshot", RootLVMProtocol, r, pv, parent)
}

func (n Native) runRootGuard(ctx context.Context, operation, protocol string, input any, pv, parent *os.File) error {
	if !lease.Held(ctx) || pv == nil {
		return errors.New("ROOT_SNAPSHOT_HOST_LEASE_REQUIRED")
	}
	guard, err := sealedGuard(n.guard())
	if err != nil {
		return err
	}
	defer guard.Close()
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	cmd := exec.Command("/proc/self/fd/5", "storage-internal", operation)
	lease.Attach(ctx, cmd)
	if len(cmd.ExtraFiles) != 1 {
		return errors.New("ROOT_SNAPSHOT_EXACT_HOST_LEASE_REQUIRED")
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, pv, guard)
	if parent != nil {
		cmd.ExtraFiles = append(cmd.ExtraFiles, parent)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = strings.NewReader(string(raw))
	out := &commandOutput{}
	cmd.Stdout, cmd.Stderr = out, out
	// The guard owns its independent deadline. Worker cancellation or death
	// must not kill the only process that can finish/resume the exact origin.
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("ROOT_SNAPSHOT_GUARD_FAILED: %w; %s", err, strings.TrimSpace(string(out.data)))
	}
	if strings.TrimSpace(string(out.data)) != protocol {
		return errors.New("ROOT_SNAPSHOT_GUARD_RESULT_UNKNOWN")
	}
	return nil
}

// RunRootLVMSnapshot is called only by the root owner's independent guard,
// after canonical boot/firmware/control verification with its inherited lease.
// All input and output is buffered before freeze / after confirmed resume.
func RunRootLVMSnapshot(ctx context.Context, r RootSnapshotRequest) (result error) {
	if err := verifyRootExecution(ctx, r); err != nil {
		return err
	}
	return runRootLVMCommand(ctx, r, append([]string{"lvcreate"}, snapshotArgs(r.SnapshotRequest)...))
}

func verifyRootExecution(ctx context.Context, r RootSnapshotRequest) error {
	if os.Geteuid() != 0 || !lease.Held(ctx) {
		return errors.New("ROOT_SNAPSHOT_HOST_LEASE_REQUIRED")
	}
	if err := r.validate(); err != nil {
		return err
	}
	var executable unix.Statfs_t
	if unix.Statfs("/proc/self/exe", &executable) != nil || executable.Type != unix.TMPFS_MAGIC {
		return errors.New("ROOT_SNAPSHOT_SEALED_EXECUTABLE_REQUIRED")
	}
	seals, err := unix.FcntlInt(5, unix.F_GET_SEALS, 0)
	if err != nil || seals&(unix.F_SEAL_WRITE|unix.F_SEAL_SEAL) != unix.F_SEAL_WRITE|unix.F_SEAL_SEAL {
		return errors.New("ROOT_SNAPSHOT_EXECUTABLE_NOT_SEALED")
	}
	var self, copy unix.Stat_t
	if unix.Stat("/proc/self/exe", &self) != nil || unix.Fstat(5, &copy) != nil || self.Dev != copy.Dev || self.Ino != copy.Ino {
		return errors.New("ROOT_SNAPSHOT_EXECUTABLE_CHANGED")
	}
	actual, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return err
	}
	if actual == nil || !reflect.DeepEqual(*actual, r.Root) {
		return errors.New("ROOT_SNAPSHOT_CONTROL_CHANGED")
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	root, err := inventory.InspectRootOverlay(raw)
	if err != nil || root.MountPoint != "/ext_overlay" || root.Device != r.Device {
		return errors.New("ROOT_SNAPSHOT_ACTUAL_ROOT_CHANGED")
	}
	var pinned, alias unix.Stat_t
	if unix.Fstat(4, &pinned) != nil || unix.Lstat(r.PVPath, &alias) != nil || pinned.Mode&unix.S_IFMT != unix.S_IFBLK || pinned.Dev != alias.Dev || pinned.Ino != alias.Ino || pinned.Rdev != alias.Rdev {
		return errors.New("ROOT_SNAPSHOT_PV_CHANGED")
	}
	if err = ownedMapping(r.Device, r.Pool, r.Volume, false); err != nil {
		return err
	}
	if err = ProbeRootSnapshotRuntime(ctx); err != nil {
		return err
	}
	return nil
}

func runRootLVMCommand(ctx context.Context, r RootSnapshotRequest, args []string) (result error) {
	runtime, err := newRootLVMRuntime("/tmp", "/tmp/lock/lvm")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, runtime.close()) }()
	commandCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := runtime.command(commandCtx, args...)
	out := &commandOutput{}
	cmd.Stdout, cmd.Stderr = out, out
	// Never stream LVM diagnostics into a worker that may itself be waiting on
	// its root. Preserve a bounded diagnostic only after finally-resume.
	if err = superviseRootCommand(commandCtx, cmd, func() error { return ResumeRootOwned(ctx, r.Device, r.Root) }); err != nil {
		return fmt.Errorf("ROOT_SNAPSHOT_COMMAND_FAILED: %w; %s", err, strings.TrimSpace(string(out.data)))
	}
	return nil
}
