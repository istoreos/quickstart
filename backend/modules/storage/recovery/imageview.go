package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/guestfs"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

type ImageViews struct {
	Reader    Reader
	Workspace appvolume.Binding
	MaxBytes  int64
}

func (n ImageViews) Guard(ctx context.Context) error {
	f, _, e := OpenDirectory(ctx, n.Reader, n.Workspace)
	if e == nil {
		f.Close()
	}
	return e
}

type boundedOutput struct {
	data     []byte
	limit    int
	overflow bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	size := len(p)
	if len(p) > b.limit-len(b.data) {
		b.overflow = true
		p = p[:max(0, b.limit-len(b.data))]
	}
	b.data = append(b.data, p...)
	return size, nil
}
func nativeIncus(ctx context.Context, args ...string) ([]byte, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	// Once accepted, wait for the CLI supervisor to finish. Killing only the
	// client can leave an Incus operation running after its lease was released.
	argv := append([]string{"-c", `"$@"`, "quickstart-recovery-incus", "/usr/bin/incus"}, args...)
	cmd := exec.Command("/bin/sh", argv...)
	lease.Attach(ctx, cmd)
	attachView(ctx, cmd)
	stdout := &boundedOutput{limit: 1024 * 1024}
	stderr := &boundedOutput{limit: 16 * 1024}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if e := cmd.Run(); e != nil {
		return nil, errors.New("RECOVERY_INCUS_COMMAND_FAILED: 请查看所属模块诊断和原任务")
	}
	if stdout.overflow {
		return nil, errors.New("RECOVERY_INCUS_RESPONSE_LIMIT")
	}
	return stdout.data, nil
}

var ownerUUID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var imageFingerprint = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ownerSnapshotNames(r ViewRecord) (string, string, error) {
	if r.Source.Owner != "lighthost" || r.Point.Owner != "lighthost" || !ownerUUID.MatchString(r.Source.ID) || !ownerUUID.MatchString(r.Point.ID) || !imagePointScope(r.Source, r.Point) || r.Point.SourceID != r.Source.ID {
		return "", "", errors.New("RECOVERY_IMAGE_SOURCE_INVALID")
	}
	if r.Source.Kind != "system_container" && r.Source.Kind != "virtual_machine" {
		return "", "", ErrGuestFilesystemRequired
	}
	return "lh-" + strings.ReplaceAll(r.Source.ID, "-", ""), "lhsp-" + strings.ReplaceAll(r.Point.ID, "-", ""), nil
}
func (n ImageViews) Prepare(ctx context.Context, path string, r *ViewRecord, save func() error) error {
	if e := n.Guard(ctx); e != nil {
		return e
	}
	if e := (hotplug.Native{}).Ready(ctx); e != nil {
		return e
	}
	instance, snapshot, e := ownerSnapshotNames(*r)
	if e != nil {
		return e
	}
	raw, e := nativeIncus(ctx, "query", "/1.0/instances/"+instance)
	if e != nil {
		return e
	}
	var actual struct {
		Config  map[string]string            `json:"config"`
		Type    string                       `json:"type"`
		Devices map[string]map[string]string `json:"expanded_devices"`
	}
	expectedType := "container"
	if r.Source.Kind == "virtual_machine" {
		expectedType = "virtual-machine"
	}
	if json.Unmarshal(raw, &actual) != nil || actual.Config["user.lighthost.environment_id"] != r.Source.ID || actual.Type != expectedType {
		return errors.New("RECOVERY_IMAGE_OWNER_CHANGED")
	}
	if expectedType == "virtual-machine" {
		if e = singleGuestDisk(actual.Devices); e != nil {
			return e
		}
		raw, e = nativeIncus(ctx, "query", "/1.0/instances/"+instance+"/snapshots/"+snapshot)
		if e != nil {
			return e
		}
		var snap struct {
			Config  map[string]string            `json:"config"`
			Devices map[string]map[string]string `json:"expanded_devices"`
		}
		if json.Unmarshal(raw, &snap) != nil || snap.Config["user.lighthost.environment_id"] != r.Source.ID {
			return errors.New("RECOVERY_IMAGE_SNAPSHOT_OWNER_CHANGED")
		}
		if e = singleGuestDisk(snap.Devices); e != nil {
			return e
		}
		// The default VG plus a full VM snapshot name can exceed DM's 127-byte
		// limit. Incus can COW-copy the inactive snapshot without activating its
		// long block name. Export a stopped, short-named private copy instead.
		r.TemporaryInstance = "qv-" + r.ID
		if e = save(); e != nil {
			return e
		}
		if _, e = nativeIncus(ctx, "copy", instance+"/"+snapshot, r.TemporaryInstance, "-c", "user.quickstart.view="+r.ID, "-c", "user.quickstart.point="+r.Point.ID, "-c", "user.quickstart.source="+r.Source.ID, "-c", "user.lighthost.environment_id=", "-c", "boot.autostart=false"); e != nil {
			return e
		}
		if e = verifyGuestCopy(ctx, *r); e != nil {
			return e
		}
	}
	// The alias and owner tags are durable before publish; GC can find an
	// image even when the worker died before saving its fingerprint.
	r.Image = "qs-view-" + r.ID
	if e = save(); e != nil {
		return e
	}
	imageSource := instance + "/" + snapshot
	if r.TemporaryInstance != "" {
		imageSource = r.TemporaryInstance
	}
	if _, e = nativeIncus(ctx, "publish", imageSource, "user.quickstart.view="+r.ID, "user.quickstart.point="+r.Point.ID, "--alias", r.Image, "--compression", "none", "--quiet"); e != nil {
		return e
	}
	prefix := filepath.Join(path, "image")
	if _, e = nativeIncus(ctx, "image", "export", r.Image, prefix, "--quiet"); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	maxBytes := n.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 4 * 1024 * 1024 * 1024
	}
	f, free, e := OpenDirectory(ctx, n.Reader, n.Workspace)
	if e != nil {
		return e
	}
	f.Close()
	if free < 16*1024*1024 {
		return errors.New("RECOVERY_WORKSPACE_FULL")
	}
	if maxBytes > int64(free)-8*1024*1024 {
		maxBytes = int64(free) - 8*1024*1024
	}
	if expectedType == "virtual-machine" {
		return prepareGuestImage(ctx, path, prefix, r, save, maxBytes)
	}
	data, view := filepath.Join(path, "data"), filepath.Join(path, "view")
	if e = os.Mkdir(data, 0700); e != nil {
		return e
	}
	if e = os.Mkdir(view, 0700); e != nil {
		return e
	}
	archive, e := os.Open(prefix + ".tar")
	if e != nil {
		return e
	}
	defer archive.Close()
	root, e := os.OpenRoot(data)
	if e != nil {
		return e
	}
	defer root.Close()
	materialized, e := MaterializeImage(ctx, archive, root, maxBytes)
	if e != nil {
		return e
	}
	r.Materialized = &materialized
	if e = save(); e != nil {
		return e
	}
	if e = archive.Close(); e != nil {
		return e
	}
	if e = os.Remove(prefix + ".tar"); e != nil {
		return e
	}
	if e = unix.Mount(data, view, "", unix.MS_BIND, ""); e != nil {
		return e
	}
	if e = unix.Mount("", view, "", unix.MS_REMOUNT|unix.MS_BIND|unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); e != nil {
		return e
	}
	mount, e := imageViewMount(path, *r)
	if e != nil {
		return e
	}
	r.MountID = mount.ID
	r.MountDevice = mount.Device
	return save()
}
func imageViewMount(path string, r ViewRecord) (appmount.Mount, error) {
	data, e := appmount.Open(filepath.Join(path, "data"), false)
	if e != nil {
		return appmount.Mount{}, e
	}
	defer data.Close()
	view, e := appmount.Open(filepath.Join(path, "view"), false)
	if e != nil {
		return appmount.Mount{}, e
	}
	defer view.Close()
	dm, e := appmount.Location(data)
	if e != nil {
		return appmount.Mount{}, e
	}
	vm, e := appmount.Location(view)
	if e != nil {
		return vm, e
	}
	relative, e := filepath.Rel(dm.Target, filepath.Join(path, "data"))
	if e != nil {
		return vm, e
	}
	if vm.ID == dm.ID || vm.Device != dm.Device || vm.Root != filepath.Join(dm.Root, relative) || !strings.Contains(","+vm.Options+",", ",ro,") || r.MountID != 0 && r.BootID == bootID() && vm.ID != r.MountID || r.MountDevice != "" && r.MountDevice != vm.Device {
		return vm, errors.New("RECOVERY_VIEW_IDENTITY_CHANGED")
	}
	return vm, nil
}
func (n ImageViews) Cleanup(ctx context.Context, path string, r ViewRecord) error {
	if e := n.Guard(ctx); e != nil {
		return e
	}
	if r.Guest != nil {
		if e := guestfs.Unmount(path, *r.Guest, r.MountID, r.BootID, bootID()); e != nil {
			return e
		}
	}
	view, e := appmount.Open(filepath.Join(path, "view"), false)
	if e == nil {
		mount, e := appmount.Location(view)
		view.Close()
		if e != nil {
			return e
		}
		if mount.Target == filepath.Join(path, "view") && r.Guest == nil {
			if _, e = imageViewMount(path, r); e != nil {
				return e
			}
			if e = unix.Unmount(filepath.Join(path, "view"), 0); e != nil {
				return e
			}
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if r.Image == "" && r.TemporaryInstance == "" {
		return nil
	}
	if e := (hotplug.Native{}).Ready(ctx); e != nil {
		return e
	}
	if r.Image != "" {
		raw, e := nativeIncus(ctx, "image", "list", "--format", "json")
		if e != nil {
			return e
		}
		var images []struct {
			Fingerprint string            `json:"fingerprint"`
			Properties  map[string]string `json:"properties"`
		}
		if json.Unmarshal(raw, &images) != nil {
			return errors.New("RECOVERY_IMAGE_LIST_INVALID")
		}
		for _, image := range images {
			if image.Properties["user.quickstart.view"] != r.ID {
				continue
			}
			if image.Properties["user.quickstart.point"] != r.Point.ID || !imageFingerprint.MatchString(image.Fingerprint) {
				return errors.New("RECOVERY_IMAGE_CLEANUP_IDENTITY_CHANGED")
			}
			if _, e = nativeIncus(ctx, "image", "delete", image.Fingerprint); e != nil {
				return e
			}
		}
	}
	return removeGuestCopy(ctx, r)
}
func (v *ViewLease) ReadOnlyDirectory() (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.file == nil || v.Record.State != "ready" {
		return "", errors.New("RECOVERY_VIEW_RELEASED")
	}
	driver, ok := v.manager.Driver.(viewDirectory)
	if !ok {
		return "", errors.New("RECOVERY_VIEW_DIRECTORY_UNSUPPORTED")
	}
	return driver.Directory(v.Path, v.Record)
}
func (n ImageViews) Directory(path string, r ViewRecord) (string, error) {
	if r.Source.Kind == "virtual_machine" {
		if r.Guest == nil {
			return "", ErrGuestFilesystemRequired
		}
		return guestfs.Directory(path, *r.Guest, r.MountID, r.BootID, bootID())
	}
	if _, e := imageViewMount(path, r); e != nil {
		return "", e
	}
	return filepath.Join(path, "view"), nil
}
