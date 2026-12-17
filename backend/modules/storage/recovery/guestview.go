package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/guestfs"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

func imagePointScope(source Source, point Point) bool {
	if source.Owner != "lighthost" {
		return false
	}
	if source.Kind == "system_container" {
		return point.Scope == "legacy_root_config"
	}
	if source.Kind != "virtual_machine" {
		return false
	}
	if point.Scope == "legacy_root_config" {
		return point.ManagedDiskCount == nil || *point.ManagedDiskCount == 0
	}
	return source.Kind == "virtual_machine" && point.Scope == "complete_collection" && point.ManagedDiskCount != nil && *point.ManagedDiskCount == 0
}

type guestCopy struct {
	Name   string            `json:"name"`
	Type   string            `json:"type"`
	Status string            `json:"status"`
	Config map[string]string `json:"config"`
}

func validGuestCopy(actual guestCopy, r ViewRecord) error {
	if !viewID.MatchString(r.ID) || r.Source.Kind != "virtual_machine" || r.Source.Owner != "lighthost" || r.TemporaryInstance != "qv-"+r.ID {
		return errors.New("GUEST_PRIVATE_COPY_NAME_INVALID")
	}
	if _, _, err := ownerSnapshotNames(r); err != nil {
		return err
	}
	if actual.Name != r.TemporaryInstance || actual.Type != "virtual-machine" || actual.Config["user.quickstart.view"] != r.ID || actual.Config["user.quickstart.point"] != r.Point.ID || actual.Config["user.quickstart.source"] != r.Source.ID || actual.Config["user.lighthost.environment_id"] != "" {
		return errors.New("GUEST_PRIVATE_COPY_IDENTITY_CHANGED: 临时 VM 副本归属未核实，保留资源等待所属模块核对")
	}
	if actual.Status != "Stopped" || actual.Config["boot.autostart"] != "false" {
		return errors.New("GUEST_PRIVATE_COPY_STATE_CHANGED: 临时副本并非已停止且禁止自启，不能自动清理")
	}
	return nil
}

func verifyGuestCopy(ctx context.Context, r ViewRecord) error {
	if !viewID.MatchString(r.ID) || r.TemporaryInstance != "qv-"+r.ID {
		return errors.New("GUEST_PRIVATE_COPY_NAME_INVALID")
	}
	raw, e := nativeIncus(ctx, "query", "/1.0/instances/"+r.TemporaryInstance)
	if e != nil {
		return e
	}
	var actual guestCopy
	if json.Unmarshal(raw, &actual) != nil {
		return errors.New("GUEST_PRIVATE_COPY_RESPONSE_INVALID")
	}
	return validGuestCopy(actual, r)
}

func removeGuestCopy(ctx context.Context, r ViewRecord) error {
	if r.TemporaryInstance == "" {
		return nil
	}
	if !viewID.MatchString(r.ID) || r.TemporaryInstance != "qv-"+r.ID {
		return errors.New("GUEST_PRIVATE_COPY_NAME_INVALID")
	}
	raw, e := nativeIncus(ctx, "list", r.TemporaryInstance, "--format", "json")
	if e != nil {
		return e
	}
	var instances []guestCopy
	if json.Unmarshal(raw, &instances) != nil {
		return errors.New("GUEST_PRIVATE_COPY_RESPONSE_INVALID")
	}
	for _, actual := range instances {
		if actual.Name == r.TemporaryInstance {
			if e = validGuestCopy(actual, r); e != nil {
				return e
			}
			_, e = nativeIncus(ctx, "delete", r.TemporaryInstance)
			return e // Never force-stop a running copy.
		}
	}
	return nil
}

func singleGuestDisk(devices map[string]map[string]string) error {
	count := 0
	for _, d := range devices {
		if d["type"] != "disk" {
			continue
		}
		count++
		if d["path"] != "/" || d["pool"] == "" || d["source"] != "" {
			return errors.New("GUEST_LAYOUT_UNSUPPORTED: VM 含额外磁盘、外部挂载或未知根盘来源；首轮仅支持单个受管根盘")
		}
	}
	if count != 1 {
		return errors.New("GUEST_LAYOUT_UNSUPPORTED: VM 根盘数量不是 1")
	}
	return nil
}

func convertGuestCopy(ctx context.Context, source, destination *os.File) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qemu-img")
	lease.Attach(ctx, cmd)
	attachView(ctx, cmd)
	base := 3 + len(cmd.ExtraFiles)
	cmd.ExtraFiles = append(cmd.ExtraFiles, source, destination)
	cmd.Args = append(cmd.Args, "convert", "-f", "qcow2", "-O", "raw", "-n", fmt.Sprintf("/proc/self/fd/%d", base), fmt.Sprintf("/proc/self/fd/%d", base+1))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return unix.Kill(-cmd.Process.Pid, unix.SIGKILL) }
	cmd.WaitDelay = 200 * time.Millisecond
	output := &boundedOutput{limit: 16 * 1024}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Run(); err != nil {
		return errors.Join(errors.New("GUEST_CONVERSION_FAILED: VM 私有导出副本转换失败，原恢复点保持；请核对原任务和工作区容量"), ctx.Err())
	}
	return nil
}

func prepareGuestImage(ctx context.Context, path, prefix string, r *ViewRecord, save func() error, limit int64) error {
	if err := guestfs.Ready(ctx); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(path, "view"), 0700); err != nil {
		return err
	}
	// Incus supports unified tar and split metadata+QCOW2 exports. Only these
	// fixed regular files in the private view directory can become a source.
	qcowPath := prefix + ".qcow2"
	open := func(name string, flags int) (*os.File, error) {
		fd, err := unix.Open(name, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
		if err != nil {
			return nil, err
		}
		f := os.NewFile(uintptr(fd), name)
		var st unix.Stat_t
		if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0022 != 0 {
			f.Close()
			return nil, errors.New("GUEST_EXPORT_UNTRUSTED")
		}
		return f, nil
	}
	qcow, err := open(qcowPath, unix.O_RDONLY)
	if os.IsNotExist(err) {
		archive, e := open(prefix+".tar", unix.O_RDONLY)
		if e != nil {
			return e
		}
		copy, e := open(qcowPath, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
		if e != nil {
			archive.Close()
			return e
		}
		e = guestfs.ExtractDisk(ctx, archive, copy, limit)
		e = errors.Join(e, archive.Close(), copy.Close())
		if e != nil {
			return e
		}
		if e = os.Remove(prefix + ".tar"); e != nil {
			return e
		}
		qcow, err = open(qcowPath, unix.O_RDONLY)
	}
	if err != nil {
		return err
	}
	defer qcow.Close()
	info, err := qcow.Stat()
	if err != nil || info.Size() > limit {
		return errors.New("GUEST_IMAGE_CAPACITY")
	}
	size, err := guestfs.QCOWSize(qcow, uint64(limit))
	if err != nil {
		return err
	}
	raw, err := open(filepath.Join(path, "guest.raw"), unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	defer raw.Close()
	if err = raw.Truncate(int64(size)); err != nil {
		return err
	}
	err = lease.Run(ctx, "将所属模块 VM 导出副本只读转换为私有原始磁盘", func() error {
		return convertGuestCopy(ctx, qcow, raw)
	})
	if err != nil {
		return err
	}
	if err = raw.Sync(); err != nil {
		return err
	}
	layout, err := guestfs.Inspect(raw, size)
	if err != nil {
		return err
	}
	record, err := guestfs.Describe(raw, layout)
	if err != nil {
		return err
	}
	r.Guest = &record
	if err = save(); err != nil {
		return err
	}
	if err = (hotplug.Native{}).Ready(ctx); err != nil {
		return err
	}
	if err = lease.Run(ctx, "映射已识别的单盘 EXT4 副本并禁止日志回放", func() error { return guestfs.Mount(path, r.ID, record) }); err != nil {
		return err
	}
	mount, err := guestfs.CheckMount(path, record)
	if err != nil {
		return err
	}
	r.MountID = mount.ID
	r.MountDevice = mount.Device
	return save()
}

// Cached unsupported outcomes are display/admission hints, never authority to
// mount. A new policy version or a new immutable point requires fresh inspection.
func guestUnsupported(job BackupJob, source Source, point Point) string {
	if source.Kind != "virtual_machine" || job.Parameters.GuestPolicy != guestfs.Policy || job.Parameters.Source.Owner != source.Owner || job.Parameters.Source.ID != source.ID || job.Parameters.Point.ID != point.ID {
		return ""
	}
	for _, prefix := range []string{"GUEST_LAYOUT_UNSUPPORTED:", "GUEST_EXT4_NOT_CLEAN:"} {
		if strings.HasPrefix(job.Error, prefix) {
			return job.Error
		}
	}
	return ""
}
