package freeze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const LVMProtocol = "quickstart-lvm-snapshot-guard-v1"

// SnapshotRequest is private owner-to-guard input, never an HTTP command API.
// Only this fixed snapshot operation is supported. LVM performs its own
// filesystem freeze; issuing FIFREEZE beforehand causes EBUSY on Linux 6.6.
type SnapshotRequest struct {
	Pool    ownership.Pool   `json:"pool"`
	Volume  ownership.Volume `json:"volume"`
	PointID string           `json:"pointId"`
	PVPath  string           `json:"pvPath"`
	Device  string           `json:"device"`
}

var pointIdentity = regexp.MustCompile(`^[a-f0-9]{32}$`)
var deviceIdentity = regexp.MustCompile(`^[0-9]+:[0-9]+$`)
var pvAliasIdentity = regexp.MustCompile(`^/dev/quickstart-lvm-[A-Za-z0-9]+/pv$`)
var dmIdentity = regexp.MustCompile(`^LVM-[A-Za-z0-9]{64}$`)

func (r SnapshotRequest) validate() error {
	if !pointIdentity.MatchString(r.PointID) || !deviceIdentity.MatchString(r.Device) || !pvAliasIdentity.MatchString(r.PVPath) || !dmIdentity.MatchString(dmUUID(r.Pool, r.Volume)) || r.Pool.State != "ready" || r.Volume.State != "ready" {
		return errors.New("SNAPSHOT_GUARD_SCOPE_INVALID")
	}
	return (ownership.Registry{Version: 1, Pools: []ownership.Pool{r.Pool}, Volumes: []ownership.Volume{r.Volume}}).Validate()
}
func dmUUID(p ownership.Pool, v ownership.Volume) string {
	return "LVM-" + strings.ReplaceAll(p.VGUUID, "-", "") + strings.ReplaceAll(v.UUID, "-", "")
}

// ResumeOwned resumes only the exact already-admitted origin mapping. It does
// not load tables, clear metadata, discover LVs or activate missing devices.
func ResumeOwned(device string, p ownership.Pool, v ownership.Volume) error {
	return ownedMapping(device, p, v, true)
}
func ownedMapping(device string, p ownership.Pool, v ownership.Volume, resume bool) error {
	if !deviceIdentity.MatchString(device) || !dmIdentity.MatchString(dmUUID(p, v)) {
		return errors.New("SNAPSHOT_GUARD_DEVICE_INVALID")
	}
	wanted := dmUUID(p, v)
	return mappingByUUID(device, wanted, resume)
}

func checkMappingUUID(device, wanted string) error {
	raw, e := os.ReadFile("/sys/dev/block/" + device + "/dm/uuid")
	if e != nil {
		return e
	}
	if strings.TrimSpace(string(raw)) != wanted {
		return errors.New("SNAPSHOT_GUARD_ORIGIN_CHANGED")
	}
	return nil
}

// Callers bind an exact UUID and device before entry. The generic entry above
// keeps its existing origin-only validation and behavior.
func mappingByUUID(device, wanted string, resume bool) error {
	if e := checkMappingUUID(device, wanted); e != nil {
		return e
	}
	fd, e := unix.Open("/dev/mapper/control", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if e != nil {
		return e
	}
	defer unix.Close(fd)
	call := func(request uintptr) (unix.DmIoctl, error) {
		var value unix.DmIoctl
		value.Version = [3]uint32{4, 0, 0}
		value.Data_size = uint32(unsafe.Sizeof(value))
		value.Data_start = value.Data_size
		copy(value.Uuid[:], wanted)
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&value)))
		if errno != 0 {
			return value, errno
		}
		if strings.TrimRight(string(value.Uuid[:]), "\x00") != wanted {
			return value, errors.New("SNAPSHOT_GUARD_IOCTL_IDENTITY_CHANGED")
		}
		return value, nil
	}
	status, e := call(unix.DM_DEV_STATUS)
	if e != nil {
		return e
	}
	if status.Flags&unix.DM_SUSPEND_FLAG == 0 {
		return nil
	}
	if !resume {
		return errors.New("SNAPSHOT_GUARD_ORIGIN_ALREADY_SUSPENDED")
	}
	if _, e = call(unix.DM_DEV_SUSPEND); e != nil {
		return e
	}
	status, e = call(unix.DM_DEV_STATUS)
	if e != nil {
		return e
	}
	if status.Flags&unix.DM_SUSPEND_FLAG != 0 {
		return errors.New("SNAPSHOT_GUARD_RESUME_UNCONFIRMED")
	}
	return nil
}

type commandOutput struct{ data []byte }

func (o *commandOutput) Write(p []byte) (int, error) {
	n := len(p)
	if len(o.data) < 64*1024 {
		remaining := 64*1024 - len(o.data)
		if len(p) > remaining {
			p = p[:remaining]
		}
		o.data = append(o.data, p...)
	}
	return n, nil
}

func (n Native) LVMAvailable(ctx context.Context) error {
	return n.available(ctx, "recovery-lvm-version", LVMProtocol)
}

func (n Native) Snapshot(ctx context.Context, r SnapshotRequest, pv, parent *os.File) error {
	if !lease.Held(ctx) || pv == nil {
		return errors.New("SNAPSHOT_GUARD_LEASE_REQUIRED")
	}
	if e := r.validate(); e != nil {
		return e
	}
	if e := n.LVMAvailable(ctx); e != nil {
		return e
	}
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	// The independent guard survives a worker crash and owns the deadline,
	// child wait, finally-resume and inherited host/PV descriptors.
	cmd := exec.Command(n.guard(), "storage-internal", "recovery-lvm-snapshot")
	lease.Attach(ctx, cmd)
	cmd.ExtraFiles = append(cmd.ExtraFiles, pv)
	if parent != nil {
		cmd.ExtraFiles = append(cmd.ExtraFiles, parent)
	}
	cmd.Stdin = strings.NewReader(string(raw))
	out := &commandOutput{}
	cmd.Stdout = out
	cmd.Stderr = out
	if e = cmd.Run(); e != nil {
		return fmt.Errorf("SNAPSHOT_GUARD_FAILED: %w; %s", e, strings.TrimSpace(string(out.data)))
	}
	return nil
}

func RunLVMSnapshot() (result error) {
	if os.Geteuid() != 0 {
		return errors.New("SNAPSHOT_GUARD_ROOT_REQUIRED")
	}
	var r SnapshotRequest
	decoder := json.NewDecoder(io.LimitReader(os.Stdin, 16*1024))
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&r); e != nil {
		return e
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("SNAPSHOT_GUARD_INPUT_INVALID")
	}
	if e := r.validate(); e != nil {
		return e
	}
	registry, _, e := (ownership.Store{Path: ownership.Path}).Load()
	if e != nil {
		return e
	}
	poolFound, volumeFound := false, false
	for _, p := range registry.Pools {
		poolFound = poolFound || reflect.DeepEqual(p, r.Pool)
	}
	for _, v := range registry.Volumes {
		volumeFound = volumeFound || reflect.DeepEqual(v, r.Volume)
	}
	if !poolFound || !volumeFound {
		return errors.New("SNAPSHOT_GUARD_OWNER_CHANGED")
	}
	var pinned, alias unix.Stat_t
	if e = unix.Fstat(4, &pinned); e != nil {
		return e
	}
	if e = unix.Lstat(r.PVPath, &alias); e != nil {
		return e
	}
	if pinned.Mode&unix.S_IFMT != unix.S_IFBLK || pinned.Dev != alias.Dev || pinned.Ino != alias.Ino || pinned.Rdev != alias.Rdev {
		return errors.New("SNAPSHOT_GUARD_PV_CHANGED")
	}
	// An existing suspended mapping is unresolved state, never permission to
	// create a new point. Normal/failure cleanup uses the same exact UUID.
	if e = ownedMapping(r.Device, r.Pool, r.Volume, false); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := snapshotArgs(r)
	cmd := exec.CommandContext(ctx, "lvcreate", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return superviseCommand(ctx, cmd, func() error { return ResumeOwned(r.Device, r.Pool, r.Volume) })
}

func snapshotArgs(r SnapshotRequest) []string {
	return []string{"--snapshot", "--permission", "r", "--activate", "n", "--setactivationskip", "y", "--name", "qs_point_" + r.PointID, "--addtag", r.Pool.Tag, "--addtag", "quickstart.point." + r.PointID, "--devices", r.PVPath, "--nohints", r.Pool.VGName + "/" + r.Volume.Name}
}

// Kill and reap the command group before finally-resume. Resuming while a live
// late writer can still suspend the origin would make a timeout unsafe.
func superviseCommand(ctx context.Context, cmd *exec.Cmd, cleanup func() error) (result error) {
	defer func() { result = errors.Join(result, cleanup()) }()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return unix.Kill(-cmd.Process.Pid, unix.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond
	return errors.Join(cmd.Run(), ctx.Err())
}
