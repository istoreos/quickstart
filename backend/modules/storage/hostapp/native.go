package hostapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type Native struct {
	Reader      Reader
	OwnerSocket string
}

func (n Native) volume() appvolume.Native {
	return appvolume.Native{Reader: n.Reader, Purpose: "lighthost-management"}
}

type output struct {
	bytes.Buffer
	limit int
}

func (b *output) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("LIGHTHOST_OUTPUT_LIMIT")
	}
	return b.Buffer.Write(p)
}
func command(ctx context.Context, name string, args ...string) ([]byte, error) {
	return commandWithEnv(ctx, nil, name, args...)
}
func commandWithEnv(ctx context.Context, extra []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append([]string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}, extra...)
	lease.Attach(ctx, cmd)
	out, diag := &output{limit: 1024 * 1024}, &output{limit: 16 * 1024}
	cmd.Stdout = out
	cmd.Stderr = diag
	if e := cmd.Run(); e != nil {
		return nil, fmt.Errorf("LIGHTHOST_COMMAND_FAILED: %s: %w (%s)", filepath.Base(name), e, strings.TrimSpace(diag.String()))
	}
	return out.Bytes(), nil
}
func trusted(path string, limit int64) ([]byte, error) {
	f, e := appmount.Open(filepath.Dir(path), false)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > limit {
		return nil, errors.New("LIGHTHOST_FILE_UNTRUSTED")
	}
	return os.ReadFile(path)
}
func (n Native) Prerequisites(ctx context.Context, b appvolume.Binding) (string, error) {
	if !regexp.MustCompile(`^/mnt/[A-Za-z0-9_./-]+/lighthost(?:/[A-Za-z0-9_./-]+)?$`).MatchString(b.Path) {
		return "", errors.New("LIGHTHOST_RUNTIME_PATH_UNSUPPORTED: 当前所有者运行时配置需要不含空格、引号或Shell符号的管理路径")
	}
	uid, e := command(ctx, "/usr/bin/id", "-u", "lighthost")
	if e != nil {
		return "", errors.New("LIGHTHOST_INSTALLATION_INCOMPLETE: 缺少所有者系统用户，请完成LightHost安装")
	}
	gid, e := command(ctx, "/usr/bin/id", "-g", "lighthost")
	if e != nil {
		return "", e
	}
	ownerUID, e1 := strconv.ParseUint(strings.TrimSpace(string(uid)), 10, 32)
	ownerGID, e2 := strconv.ParseUint(strings.TrimSpace(string(gid)), 10, 32)
	if e1 != nil || e2 != nil {
		return "", errors.New("LIGHTHOST_INSTALLATION_INCOMPLETE")
	}
	for current := b.Path; current != "/"; current = filepath.Dir(current) {
		var st unix.Stat_t
		if e = unix.Stat(current, &st); e != nil {
			if current == b.Path && errors.Is(e, unix.ENOENT) {
				continue // The owner creates this directory only after a signed plan.
			}
			return "", e
		}
		bits := st.Mode
		if st.Uid == uint32(ownerUID) {
			bits >>= 6
		} else if st.Gid == uint32(ownerGID) {
			bits >>= 3
		}
		if bits&5 != 5 {
			return "", errors.New("LIGHTHOST_MANAGEMENT_ACCESS_REQUIRED: 管理目录及父目录需要允许所有者读取和进入，请在安装模块修复权限")
		}
	}
	raw, e := trusted("/etc/lighthost/runtime.env", 16384)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			helper, helperErr := trusted("/usr/sbin/lighthost-runtime-prepare", 128*1024)
			if helperErr != nil {
				return "", errors.New("LIGHTHOST_RUNTIME_PREPARE_MISSING: 请安装带首次初始化工具的 LightHost 软件包")
			}
			for _, name := range []string{"/usr/bin/incus", "/usr/sbin/incusd", "/usr/bin/lxcfs"} {
				if _, helperErr = trusted(name, 128*1024*1024); helperErr != nil {
					return "", errors.New("LIGHTHOST_RUNTIME_INCOMPLETE")
				}
			}
			if _, markerErr := trusted(filepath.Join(b.Path, ".lighthost-apk-bootstrap"), 0); markerErr == nil {
				_, helperErr = n.volume().Check(ctx, b, false)
			} else if errors.Is(markerErr, os.ErrNotExist) {
				_, helperErr = n.volume().Check(ctx, b, true)
			} else {
				return "", errors.New("LIGHTHOST_RUNTIME_TARGET_UNTRUSTED")
			}
			if helperErr != nil {
				return "", helperErr
			}
			return digest(append(helper, []byte(b.Path)...)), nil
		}
		return "", errors.New("LIGHTHOST_RUNTIME_NOT_INSTALLED: 请先由LightHost安装配套运行时")
	}
	runtime, e := parseOwnerRuntime(raw)
	if e != nil {
		return "", e
	}
	if runtime.root != b.Path {
		return "", errors.New("LIGHTHOST_RUNTIME_TARGET_MISMATCH: 配套运行时必须安装在选定管理目录")
	}
	resolved, e := filepath.EvalSymlinks(filepath.Join(runtime.root, "current"))
	if e != nil || !appmount.Within(resolved, b.Path) {
		return "", errors.New("LIGHTHOST_RUNTIME_OUTSIDE_TARGET")
	}
	f, e := appmount.Open(resolved, false)
	if e != nil {
		return "", e
	}
	defer f.Close()
	for _, name := range []string{"usr/bin/incus", "usr/sbin/incusd", "usr/bin/lxcfs"} {
		path := filepath.Join(resolved, name)
		if runtime.layout == "apk" {
			path = filepath.Join("/", name)
		}
		if _, e = trusted(path, 128*1024*1024); e != nil {
			return "", errors.New("LIGHTHOST_RUNTIME_INCOMPLETE")
		}
	}
	for _, path := range []string{"/etc/init.d/lighthost", "/etc/init.d/lighthost-incus"} {
		script, e := trusted(path, 128*1024)
		if e != nil {
			return "", errors.New("LIGHTHOST_COMPONENT_MISSING")
		}
		if !supportedInit(path, script) {
			return "", errors.New("LIGHTHOST_INIT_UNSUPPORTED")
		}
	}
	return digest(append(raw, []byte(resolved)...)), nil
}
func (n Native) Check(ctx context.Context, b appvolume.Binding) (*string, error) {
	value, err := n.volume().Check(ctx, b, false)
	if errors.Is(err, os.ErrNotExist) {
		return n.volume().Check(ctx, b, true)
	}
	return value, err
}
func (n Native) Prepare(ctx context.Context, b appvolume.Binding) (appvolume.Binding, error) {
	if _, e := n.Prerequisites(ctx, b); e != nil {
		return b, e
	}
	if _, e := os.Lstat("/etc/lighthost/runtime.env"); errors.Is(e, os.ErrNotExist) {
		if _, e = n.Check(ctx, b); e != nil {
			return b, e
		}
		snapshot := n.Reader.Snapshot(ctx, true)
		if e = appvolume.CheckProof(snapshot, b, true, "lighthost-management"); e != nil {
			return b, e
		}
		resource, ok := snapshot.Resource(b.ResourceID)
		if !ok || resource.Details["majorMinor"] == "" {
			return b, errors.New("LIGHTHOST_MANAGEMENT_DEVICE_UNKNOWN")
		}
		if _, e = command(ctx, "/usr/sbin/lighthost-runtime-prepare", b.Path, b.UUID, resource.Details["majorMinor"]); e != nil {
			return b, e
		}
	}
	if _, e := n.Prerequisites(ctx, b); e != nil {
		return b, e
	}
	if _, e := n.Check(ctx, b); e != nil {
		return b, e
	}
	mount, root, inode, e := n.volume().Directory(ctx, b.Path)
	if e != nil {
		return b, e
	}
	if mount != b.MountPoint || root != b.MountRoot {
		return b, errors.New("LIGHTHOST_MANAGEMENT_MOUNT_CHANGED")
	}
	b.Inode = inode
	if e = (ext4.System{}).Fstab(ctx, b.UUID, b.MountPoint, true); e != nil {
		return b, e
	}
	if e = (ext4.System{}).CheckFstab(ctx, b.UUID, b.MountPoint); e != nil {
		return b, e
	}
	return b, nil
}

// replace commits only the inspected content and preserves unrelated settings.
func replace(path string, old, next []byte, mode os.FileMode) error {
	dir, e := appmount.Open(filepath.Dir(path), false)
	if e != nil {
		return e
	}
	defer dir.Close()
	actual, e := trusted(path, 256*1024)
	if e != nil || !bytes.Equal(actual, old) {
		return errors.New("LIGHTHOST_CONFIG_CHANGED")
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".quickstart-host-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = f.Chmod(mode); e == nil {
		_, e = f.Write(next)
	}
	if e == nil {
		e = f.Sync()
	}
	if e != nil {
		return e
	}
	actual, e = trusted(path, 256*1024)
	if e != nil || !bytes.Equal(actual, old) {
		return errors.New("LIGHTHOST_CONFIG_CHANGED")
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	return dir.Sync()
}
func (n Native) Configuration(ctx context.Context) (string, error) {
	raw, e := trusted("/etc/config/lighthost", 256*1024)
	if e != nil {
		return "", e
	}
	pending, e := command(ctx, "/sbin/uci", "-q", "changes", "lighthost")
	if e != nil {
		return "", e
	}
	if len(bytes.TrimSpace(pending)) > 0 {
		return "", errors.New("LIGHTHOST_PENDING_CONFIG: 请先在原生设置中保存或撤销更改")
	}
	return digest(raw), nil
}
func (n Native) CheckRegisteredConfig(ctx context.Context, s State) error {
	path, e := command(ctx, "/sbin/uci", "-q", "get", "lighthost.@lighthost[0].data_dir")
	if e != nil || strings.TrimSuffix(string(path), "\n") != s.Management.Path {
		return registrationChanged()
	}
	if s.Pool != nil {
		name, e := command(ctx, "/sbin/uci", "-q", "get", "lighthost.@lighthost[0].storage_pool")
		if e != nil || strings.TrimSuffix(string(name), "\n") != s.Pool.Name {
			return registrationChanged()
		}
	}
	return nil
}
func (n Native) Configure(ctx context.Context, s State) (string, error) {
	if _, e := n.Check(ctx, s.Management); e != nil {
		return "", e
	}
	original, e := trusted("/etc/config/lighthost", 256*1024)
	if e != nil {
		return "", e
	}
	if s.ConfigDigest == "" || digest(original) != s.ConfigDigest {
		return "", registrationChanged()
	}
	pending, e := command(ctx, "/sbin/uci", "-q", "changes", "lighthost")
	if e != nil || len(bytes.TrimSpace(pending)) > 0 {
		return "", errors.New("LIGHTHOST_PENDING_CONFIG")
	}
	stage, e := os.MkdirTemp("/etc/config", ".quickstart-host-uci-*")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(stage)
	if e = os.WriteFile(filepath.Join(stage, "lighthost"), original, 0600); e != nil {
		return "", e
	}
	delta := filepath.Join(stage, "delta")
	if e = os.Mkdir(delta, 0700); e != nil {
		return "", e
	}
	values := [][2]string{{"data_dir", s.Management.Path}, {"enabled", "1"}}
	if s.Pool != nil {
		values = append(values, [2]string{"storage_pool", s.Pool.Name})
	}
	args := []string{"-q", "-c", stage, "-t", delta}
	for _, v := range values {
		if _, e = command(ctx, "/sbin/uci", append(args, "set", "lighthost.@lighthost[0]."+v[0]+"="+v[1])...); e != nil {
			return "", e
		}
	}
	if _, e = command(ctx, "/sbin/uci", append(args, "commit", "lighthost")...); e != nil {
		return "", e
	}
	for _, v := range values {
		got, e := command(ctx, "/sbin/uci", append(args, "get", "lighthost.@lighthost[0]."+v[0])...)
		if e != nil || strings.TrimSuffix(string(got), "\n") != v[1] {
			return "", errors.New("LIGHTHOST_CONFIG_ROUNDTRIP_FAILED")
		}
	}
	next, e := os.ReadFile(filepath.Join(stage, "lighthost"))
	if e != nil {
		return "", e
	}
	info, e := os.Stat("/etc/config/lighthost")
	if e != nil {
		return "", e
	}
	if e := replace("/etc/config/lighthost", original, next, info.Mode().Perm()); e != nil {
		return "", e
	}
	return digest(next), nil
}
func (n Native) Start(ctx context.Context, s State) error {
	if e := GuardReady(ctx, Store{Path: StatePath}, n); e != nil {
		return e
	}
	for _, path := range []string{"/etc/init.d/lighthost-incus", "/etc/init.d/lighthost"} {
		if _, e := command(ctx, path, "enable"); e != nil {
			return e
		}
		action := "start"
		if path == "/etc/init.d/lighthost" {
			action = "restart"
		}
		if _, e := command(ctx, path, action); e != nil {
			return e
		}
	}
	return nil
}
func (n Native) incus(ctx context.Context, args ...string) ([]byte, error) {
	runtime, err := readOwnerRuntime()
	if err != nil {
		return nil, err
	}
	return commandWithEnv(ctx, []string{"INCUS_DIR=" + runtime.state}, "/usr/bin/incus", args...)
}

var poolName = regexp.MustCompile(`^qs_host_[a-f0-9]{16}$`)

func (n Native) CreatePool(ctx context.Context, proof PoolSource, name string) (Pool, error) {
	source := proof.Resource
	var result Pool
	if !poolName.MatchString(name) {
		return result, errors.New("LIGHTHOST_POOL_NAME_INVALID")
	}
	// Incus owns the complete operation; no QuickStart pvcreate/vgcreate/lvcreate.
	list, e := n.incus(ctx, "storage", "list", "--format", "json")
	if e != nil {
		if e = GuardIncusReady(ctx, Store{Path: StatePath}, n); e != nil {
			return result, e
		}
		if _, e = command(ctx, "/etc/init.d/lighthost-incus", "start"); e != nil {
			return result, e
		}
		if _, e = n.incus(ctx, "admin", "waitready", "--timeout=30"); e != nil {
			return result, e
		}
		list, e = n.incus(ctx, "storage", "list", "--format", "json")
		if e != nil {
			return result, e
		}
	}
	var pools []struct {
		Name   string            `json:"name"`
		Driver string            `json:"driver"`
		Config map[string]string `json:"config"`
	}
	if e = json.Unmarshal(list, &pools); e != nil || pools == nil {
		return result, errors.New("LIGHTHOST_POOL_LIST_UNKNOWN")
	}
	exists := false
	var existingConfig map[string]string
	for _, pool := range pools {
		if pool.Name == name {
			if pool.Driver != "lvm" || pool.Config["lvm.vg_name"] != name || pool.Config["user.quickstart.intent"] != proof.Fingerprint || pool.Config["user.quickstart.source"] != source.Identity.Key {
				return result, errors.New("LIGHTHOST_POOL_CONFLICT")
			}
			exists = true
			existingConfig = pool.Config
		}
	}
	snapshot := n.Reader.Snapshot(ctx, true)
	r, ok := snapshot.Resource(source.ID)
	if !ok || r.Identity != source.Identity || r.CurrentPath != source.CurrentPath || r.ReadState != inventory.Fresh || !sameGeometry(r, source) {
		return result, errors.New("LIGHTHOST_POOL_SOURCE_CHANGED")
	}
	if exists {
		for _, field := range poolMetadata(proof) {
			value := existingConfig[field[0]]
			if value != "" && value != field[1] {
				return result, errors.New("LIGHTHOST_POOL_METADATA_CONFLICT")
			}
			if value == "" && field[1] != "" {
				if _, e = n.incus(ctx, "storage", "set", name, field[0]+"="+field[1]); e != nil {
					return result, e
				}
			}
		}
	}
	if !exists {
		if e = n.checkUnchangedSource(ctx, snapshot, proof); e != nil {
			return result, e
		}
		if r.Filesystem != "" || r.Details["pvUUID"] != "" {
			return result, errors.New("LIGHTHOST_POOL_SOURCE_NOT_EMPTY")
		}
		if _, e = writeguard.Evaluate(snapshot, writeguard.Request{Action: "lighthost-handoff", Targets: []writeguard.Target{{ID: r.ID, Mode: "erase"}}, Capabilities: []string{"lvm", "thin"}}, true); e != nil {
			return result, e
		}
		fd, e := unix.Open(r.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return result, e
		}
		defer func() {
			if fd >= 0 {
				unix.Close(fd)
			}
		}()
		var stat unix.Stat_t
		if e = unix.Fstat(fd, &stat); e != nil {
			return result, e
		}
		device := strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10) + ":" + strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10)
		if stat.Mode&unix.S_IFMT != unix.S_IFBLK || device != r.Details["majorMinor"] {
			return result, errors.New("LIGHTHOST_POOL_DEVICE_CHANGED")
		}
		var actualBytes uint64
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&actualBytes)))
		if errno != 0 || source.Capacity.BlockBytes == nil || strconv.FormatUint(actualBytes, 10) != *source.Capacity.BlockBytes {
			return result, errors.New("LIGHTHOST_PINNED_CAPACITY_CHANGED")
		}
		if e = n.checkUnchangedSource(ctx, n.Reader.Snapshot(ctx, true), proof); e != nil {
			return result, e
		}
		block := os.NewFile(uintptr(fd), r.CurrentPath)
		fd = -1
		defer block.Close()
		if _, e = pinnedCommand(ctx, block, "/usr/bin/incus", "storage", "create", name, "lvm", "source="+r.CurrentPath, "lvm.vg_name="+name, "volume.size=1GiB", "user.quickstart.intent="+proof.Fingerprint, "user.quickstart.source="+source.Identity.Key, "user.quickstart.resource_id="+source.ID, "user.quickstart.uuid="+source.Identity.UUID, "user.quickstart.purpose=host", "user.quickstart.return_to=/storage?tab=pools"); e != nil {
			return result, e
		}
	}
	for count := 0; count < 20; count++ {
		s := n.Reader.Snapshot(ctx, true)
		r, ok = s.Resource(source.ID)
		if ok && r.Identity == source.Identity && r.Details["pvUUID"] != "" {
			for _, vg := range s.Resources {
				if vg.Kind == "vg" && vg.Name == name && vg.Identity.UUID == r.Details["vgUUID"] && vg.Details["pvCount"] == "1" {
					for _, thin := range s.Resources {
						if thin.Kind == "thin-pool" && len(thin.Parents) == 1 && thin.Parents[0] == vg.ID {
							return Pool{Name: name, SourceID: r.ID, Identity: r.Identity.Key, PVUUID: r.Details["pvUUID"], VGUUID: vg.Identity.UUID, VGName: vg.Name, ThinUUID: thin.Identity.UUID}, nil
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return result, errors.New("LIGHTHOST_POOL_FACTS_UNVERIFIED: 所有者可能已创建，保留现场，不重复清除")
}
func (n Native) CheckPool(ctx context.Context, p Pool) error {
	s := n.Reader.Snapshot(ctx, true)
	r, ok := s.Resource(p.SourceID)
	if !ok {
		// A partition on a disk without a hardware serial receives a new
		// boot-scoped resource ID after reboot. The recorded PARTUUID plus
		// PV/VG UUIDs can still identify the same dedicated Incus source.
		// Never guess when more than one live partition matches.
		if !strings.HasPrefix(p.SourceID, "partition:") || !strings.HasPrefix(p.Identity, "disk:") || p.PVUUID == "" || p.VGUUID == "" {
			return errors.New("LIGHTHOST_POOL_SOURCE_MISSING_OR_CHANGED")
		}
		matches := 0
		for _, candidate := range s.Resources {
			if candidate.Kind == "partition" && candidate.Identity.Scope == "boot" && candidate.Identity.UUID != "" && strings.HasSuffix(p.Identity, ":"+candidate.Identity.UUID) && candidate.ReadState == inventory.Fresh && !candidate.ReadOnly && candidate.Details["pvUUID"] == p.PVUUID && candidate.Details["vgUUID"] == p.VGUUID {
				r = candidate
				matches++
			}
		}
		if matches != 1 {
			return errors.New("LIGHTHOST_POOL_SOURCE_MISSING_OR_CHANGED")
		}
	} else if r.ReadState != inventory.Fresh || r.ReadOnly || r.Identity.Key != p.Identity || r.Details["pvUUID"] != p.PVUUID || r.Details["vgUUID"] != p.VGUUID {
		return errors.New("LIGHTHOST_POOL_SOURCE_MISSING_OR_CHANGED")
	}
	for _, vg := range s.Resources {
		if vg.Kind == "vg" && vg.Identity.UUID == p.VGUUID && vg.Name == p.VGName && vg.ReadState == inventory.Fresh {
			for _, thin := range s.Resources {
				if thin.Kind == "thin-pool" && thin.Identity.UUID == p.ThinUUID && len(thin.Parents) == 1 && thin.Parents[0] == vg.ID && thin.ReadState == inventory.Fresh && !thin.ReadOnly {
					return nil
				}
			}
		}
	}
	return errors.New("LIGHTHOST_POOL_UUID_MISSING")
}

func sameGeometry(a, b inventory.Resource) bool {
	return reflect.DeepEqual(a.Extent, b.Extent) && reflect.DeepEqual(a.Capacity.BlockBytes, b.Capacity.BlockBytes) && reflect.DeepEqual(a.Parents, b.Parents) && a.Details["logicalSectorBytes"] == b.Details["logicalSectorBytes"] && a.Details["majorMinor"] == b.Details["majorMinor"] && a.Details["kernelRangeState"] == b.Details["kernelRangeState"] && a.Details["kernelStart512"] == b.Details["kernelStart512"] && a.Details["kernelLength512"] == b.Details["kernelLength512"]
}

func pinnedCommand(ctx context.Context, source *os.File, name string, args ...string) ([]byte, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	argv := append([]string{"-c", `trap '' HUP INT TERM; "$@" 3<&- & child=$!; wait "$child"`, "quickstart-incus-storage-source", name}, args...)
	cmd := exec.Command("/bin/sh", argv...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	if name == "/usr/bin/incus" {
		runtime, err := readOwnerRuntime()
		if err != nil {
			return nil, err
		}
		cmd.Env = append(cmd.Env, "INCUS_DIR="+runtime.state)
	}
	cmd.ExtraFiles = []*os.File{source}
	lease.Attach(ctx, cmd)
	out, diag := &output{limit: 1024 * 1024}, &output{limit: 16 * 1024}
	cmd.Stdout = out
	cmd.Stderr = diag
	if e := cmd.Run(); e != nil {
		return nil, fmt.Errorf("LIGHTHOST_OWNER_CREATE_FAILED: %w (%s)", e, strings.TrimSpace(diag.String()))
	}
	return out.Bytes(), nil
}

func poolMetadata(proof PoolSource) [][2]string {
	return [][2]string{{"user.quickstart.resource_id", proof.Resource.ID}, {"user.quickstart.uuid", proof.Resource.Identity.UUID}, {"user.quickstart.purpose", "host"}, {"user.quickstart.return_to", "/storage?tab=pools"}}
}

// Vendor scripts are only read as service entry points, never patched or pinned
// to one package release. Arguments and future updates remain owner-managed.
func supportedInit(path string, raw []byte) bool {
	return len(raw) > 0 && bytes.Contains(raw, []byte("start_service()")) && !strings.Contains(path, "..")
}

func (n Native) Source(ctx context.Context, s inventory.Snapshot, r inventory.Resource) (PoolSource, error) {
	p, e := CaptureSource(s, r)
	if e != nil {
		return p, e
	}
	p.GPTDigest, e = n.sourceGPT(ctx, s, r)
	return p, e
}
func (n Native) sourceGPT(ctx context.Context, s inventory.Snapshot, r inventory.Resource) (string, error) {
	if r.Kind != "partition" {
		return "", nil
	}
	if len(r.Parents) != 1 || r.Extent == nil {
		return "", errors.New("LIGHTHOST_RANGE_UNKNOWN")
	}
	parent, ok := s.Resource(r.Parents[0])
	if !ok {
		return "", errors.New("LIGHTHOST_PARENT_MISSING")
	}
	table, e := (ext4.System{}).GPT(ctx, parent)
	if e != nil {
		return "", e
	}

	start, e1 := strconv.ParseUint(r.Extent.StartSector, 10, 64)
	length, e2 := strconv.ParseUint(r.Extent.LengthSectors, 10, 64)
	part, e3 := strconv.ParseUint(r.Details["partitionNumber"], 10, 32)
	if e1 != nil || e2 != nil || e3 != nil || part == 0 || length == 0 || r.Extent.LogicalSectorBytes != r.Details["logicalSectorBytes"] || strconv.FormatUint(table.Sector, 10) != r.Extent.LogicalSectorBytes {
		return "", errors.New("LIGHTHOST_RANGE_UNKNOWN")
	}
	if e = table.CheckPartition(uint32(part), start, length, r.Identity.UUID); e != nil {
		return "", e
	}
	return table.Digest, nil

}
func (n Native) checkUnchangedSource(ctx context.Context, s inventory.Snapshot, p PoolSource) error {
	if e := CheckSource(s, p); e != nil {
		return e
	}
	digest, e := n.sourceGPT(ctx, s, p.Resource)
	if e != nil {
		return e
	}
	if digest != p.GPTDigest {
		return errors.New("LIGHTHOST_APPROVED_GPT_CHANGED")
	}
	return nil
}

// Installation accepts the packaged first-run helper before the target exists.
// Per-target identity checks and all writes remain in a signed handoff task.
func (n Native) Installation(ctx context.Context) error {
	runtime, e := readOwnerRuntime()
	if e != nil {
		if _, statErr := os.Lstat("/etc/lighthost/runtime.env"); errors.Is(statErr, os.ErrNotExist) {
			if _, helperErr := trusted("/usr/sbin/lighthost-runtime-prepare", 128*1024); helperErr == nil {
				return nil
			}
		}
		return errors.New("LIGHTHOST_RUNTIME_NOT_INSTALLED: 请先完成LightHost配套运行时安装")
	}
	_, e = n.Prerequisites(ctx, appvolume.Binding{Path: runtime.root})
	return e
}
