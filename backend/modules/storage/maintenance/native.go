package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

type Native struct{ Reader Reader }

func (n Native) pin(ctx context.Context, r inventory.Resource) (*os.File, error) {
	fd, e := unix.Open(r.CurrentPath, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), r.CurrentPath)
	good := false
	defer func() {
		if !good {
			f.Close()
		}
	}()
	var st unix.Stat_t
	if e = unix.Fstat(fd, &st); e != nil {
		return nil, e
	}
	mm := fmt.Sprintf("%d:%d", unix.Major(uint64(st.Rdev)), unix.Minor(uint64(st.Rdev)))
	var size uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&size)))
	if errno != 0 || st.Mode&unix.S_IFMT != unix.S_IFBLK || mm != r.Details["majorMinor"] || r.Capacity.BlockBytes == nil || *r.Capacity.BlockBytes != strconv.FormatUint(size, 10) {
		return nil, errors.New("MAINTENANCE_BLOCK_CHANGED")
	}
	current, ok := n.Reader.Snapshot(ctx, true).Resource(r.ID)
	if !ok || !current.Identity.Reliable || current.Identity.Key != r.Identity.Key || current.CurrentPath != r.CurrentPath || current.Revision != r.Revision || current.ReadState != inventory.Fresh {
		return nil, errors.New("MAINTENANCE_IDENTITY_CHANGED")
	}
	good = true
	return f, nil
}
func boundedCommand(ctx context.Context, cmd *exec.Cmd) ([]byte, int, error) {
	var exit int
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil, exit, e
	}
	if e = cmd.Start(); e != nil {
		return nil, exit, e
	}
	raw, readErr := io.ReadAll(io.LimitReader(pipe, 256*1024+1))
	if len(raw) > 256*1024 {
		_ = cmd.Process.Kill()
	}
	e = cmd.Wait()
	if readErr != nil {
		return nil, exit, readErr
	}
	if len(raw) > 256*1024 {
		return nil, exit, errors.New("MAINTENANCE_OUTPUT_TOO_LARGE")
	}
	if e != nil {
		var status *exec.ExitError
		if !errors.As(e, &status) {
			return raw, exit, e
		}
		exit = status.ExitCode()
	}
	return raw, exit, nil
}

var smartDeviceType = regexp.MustCompile(`^[a-z0-9,+-]{1,48}$`)

func (n Native) smart(ctx context.Context, r inventory.Resource, action string) (Report, error) {
	f, e := n.pin(ctx, r)
	if e != nil {
		return Report{}, e
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// Resolve the native device transport from smartctl's own read-only scan;
	// then operate through the held descriptor rather than reopening /dev/sdX.
	raw, exit, e := boundedCommand(ctx, exec.CommandContext(ctx, "smartctl", "--scan", "-j"))
	if e != nil || exit != 0 {
		return Report{}, errors.New("SMART_TRANSPORT_UNKNOWN")
	}
	var scan struct {
		Devices []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"devices"`
	}
	if json.Unmarshal(raw, &scan) != nil {
		return Report{}, errors.New("SMART_SCAN_INVALID")
	}
	kind := ""
	for _, d := range scan.Devices {
		if d.Name == r.CurrentPath && smartDeviceType.MatchString(d.Type) {
			if kind != "" {
				return Report{}, errors.New("SMART_TRANSPORT_AMBIGUOUS")
			}
			kind = d.Type
		}
	}
	if kind == "" {
		return Report{State: "unsupported", Message: "设备或透传链路未提供可识别SMART接口", SampledAt: time.Now().UTC()}, nil
	}
	args := []string{"-j", "-a", "-n", "standby,3", "-d", kind}
	if action != "" {
		args = append(args, "-t", action)
	}
	args = append(args, "/proc/self/fd/3")
	cmd := exec.CommandContext(ctx, "smartctl", args...)
	cmd.ExtraFiles = []*os.File{f}
	lease.Attach(ctx, cmd)
	raw, exit, e = boundedCommand(ctx, cmd)
	if e != nil {
		return Report{}, e
	}
	return DecodeSMART(raw, exit, action != "")
}
func (n Native) md(ctx context.Context, r inventory.Resource) (Report, error) {
	f, e := n.pin(ctx, r)
	if e != nil {
		return Report{}, e
	}
	defer f.Close()
	base := filepath.Join("/sys/dev/block", r.Details["majorMinor"], "md")
	read := func(field string) (string, error) {
		b, e := os.ReadFile(filepath.Join(base, field))
		return strings.TrimSpace(string(b)), e
	}
	uuid, e := read("uuid")
	wanted, e2 := mdadmconfig.NormalizeUUID(r.Identity.UUID)
	got, e3 := mdadmconfig.NormalizeUUID(uuid)
	if e != nil || e2 != nil || e3 != nil || wanted != got {
		return Report{}, errors.New("MD_UUID_CHANGED")
	}
	report := Report{State: "unknown", Message: "MD活动尚未核实", SampledAt: time.Now().UTC()}
	action, e := read("sync_action")
	if os.IsNotExist(e) {
		level, _ := read("level")
		if level == "raid0" || level == "linear" {
			report.State = "unsupported"
			report.Message = "该级别没有冗余一致性检查"
			return report, nil
		}
	}
	if e != nil {
		return report, e
	}
	report.Action = action
	report.State = "running"
	report.Message = "内核正在进行 " + action
	if action == "idle" {
		report.State = "unknown"
		report.Message = "内核当前空闲；未据此判断上次维护完成"
	} else if action == "frozen" {
		report.State = "unknown"
		report.Message = "内核同步被冻结，不能判断维护完成"
	}
	if text, e := read("sync_completed"); e == nil {
		fields := strings.Fields(text)
		if len(fields) == 3 && fields[1] == "/" {
			_, e1 := strconv.ParseUint(fields[0], 10, 64)
			total, e2 := strconv.ParseUint(fields[2], 10, 64)
			if e1 == nil && e2 == nil && total > 0 {
				report.Completed = &fields[0]
				report.Total = &fields[2]
			}
		}
	}
	for field, target := range map[string]**string{"mismatch_cnt": &report.MismatchSectors, "degraded": &report.Degraded} {
		text, e := read(field)
		if e == nil {
			if _, e = strconv.ParseUint(text, 10, 64); e == nil {
				*target = &text
			}
		}
	}
	if report.Degraded == nil {
		return report, errors.New("MD_DEGRADED_UNKNOWN")
	}
	return report, nil
}
func (n Native) Read(ctx context.Context, r inventory.Resource) (Report, error) {
	if r.Kind == "md" {
		return n.md(ctx, r)
	}
	return n.smart(ctx, r, "")
}
func (n Native) Start(ctx context.Context, r inventory.Resource, action string) (Report, error) {
	if !lease.Held(ctx) || !validAction(r.Kind, action) || r.ReadOnly {
		return Report{}, errors.New("MAINTENANCE_LEASE_AND_ELIGIBILITY_REQUIRED")
	}
	if r.Kind != "md" {
		before, e := n.smart(ctx, r, "")
		if e != nil {
			return before, e
		}
		if before.State == "unsupported" || before.State == "sleeping" {
			return before, nil
		}
		if before.SelfState == "running" || before.OfflineState == "running" {
			return before, errors.New("SMART_ALREADY_RUNNING")
		}
		if action != "offline" && before.SelfState == "" {
			return Report{State: "unsupported", Message: "此协议尚未提供可识别自检阶段，暂停提交，历史仍可查看"}, nil
		}
		if action == "offline" && before.OfflineState == "" {
			return Report{State: "unsupported", Message: "未提供可识别的离线收集状态，暂停提交"}, nil
		}
		result, e := n.smart(ctx, r, action)
		if e != nil {
			return result, e
		}
		result.RequestedAction = action
		result.BaselineFingerprint = before.HistoryFingerprint
		if action == "offline" {
			result.BaselineFingerprint = before.OfflineState
		}
		boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if err != nil {
			return result, err
		}
		result.EvidenceBoot = strings.TrimSpace(string(boot))
		return result, nil
	}
	before, e := n.md(ctx, r)
	if e != nil {
		return before, e
	}
	if before.Action != "idle" || before.Degraded == nil || *before.Degraded != "0" {
		return before, errors.New("MD_BUSY_OR_DEGRADED")
	}
	f, e := n.pin(ctx, r)
	if e != nil {
		return Report{}, e
	}
	defer f.Close()
	cursor, _, e := kernelMessages()
	if e != nil {
		return Report{}, e
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		return Report{}, e
	}
	path := filepath.Join("/sys/dev/block", r.Details["majorMinor"], "md/sync_action")
	control, e := os.OpenFile(path, os.O_WRONLY, 0)
	if e != nil {
		return Report{}, e
	}
	defer control.Close()
	// Check the held instance again after opening the control attribute.
	fresh, e := n.md(ctx, r)
	if e != nil || fresh.Action != "idle" || fresh.Degraded == nil || *fresh.Degraded != "0" {
		return fresh, errors.New("MD_STATE_CHANGED")
	}
	if _, e = control.WriteString(action); e != nil {
		return Report{}, e
	}
	result, e := n.md(ctx, r)
	if e != nil {
		return result, e
	}
	if result.Action != action && result.Action != "idle" {
		return result, errors.New("MD_START_NOT_VERIFIED")
	}
	result.EvidenceCursor = strconv.FormatUint(cursor, 10)
	result.EvidenceBoot = strings.TrimSpace(string(boot))
	result.RequestedAction = action
	result.State = "running"
	return result, nil
}
func shares(snapshot inventory.Snapshot, r inventory.Resource, b Binding) bool {
	seen := map[string]bool{}
	var visit func(inventory.Resource) bool
	visit = func(x inventory.Resource) bool {
		if seen[x.ID] {
			return false
		}
		seen[x.ID] = true
		for _, id := range b.Physical {
			if id == x.ID+"|"+x.Identity.Key {
				return true
			}
		}
		for _, id := range x.Parents {
			if parent, ok := snapshot.Resource(id); ok && visit(parent) {
				return true
			}
		}
		return false
	}
	return visit(r)
}

func (n Native) Busy(ctx context.Context, snapshot inventory.Snapshot, b Binding) error {
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && shares(snapshot, r, b) {
			if r.Details["mdActivityState"] != "fresh" {
				return errors.New("MAINTENANCE_MD_ACTIVITY_UNKNOWN")
			}
			if action := r.Details["mdSyncAction"]; action != "idle" {
				return fmt.Errorf("MAINTENANCE_DEFERRED: 同物理来源MD正在%s", action)
			}
		}
	}
	read := func() (map[string]ioSample, error) {
		values := map[string]ioSample{}
		for _, identity := range b.Physical {
			parts := strings.SplitN(identity, "|", 2)
			r, ok := snapshot.Resource(parts[0])
			if !ok {
				return nil, errors.New("MAINTENANCE_SOURCE_MISSING")
			}
			raw, e := os.ReadFile(filepath.Join("/sys/dev/block", r.Details["majorMinor"], "stat"))
			if e != nil {
				return nil, e
			}
			value, e := parseIO(raw)
			if e != nil {
				return nil, e
			}
			values[identity] = value
		}
		return values, nil
	}
	before, e := read()
	if e != nil {
		return e
	}
	start := time.Now()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(250 * time.Millisecond):
	}
	after, e := read()
	if e != nil {
		return e
	}
	for id, first := range before {
		if e := ioConflict(first, after[id], time.Since(start)); e != nil {
			return e
		}
	}
	return nil
}
