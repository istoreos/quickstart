package ext4

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"golang.org/x/sys/unix"
)

type System struct{}
type limitedOutput struct{ bytes.Buffer }

func (w *limitedOutput) Write(raw []byte) (int, error) {
	n := len(raw)
	if w.Len() < 8192 {
		keep := 8192 - w.Len()
		if keep > n {
			keep = n
		}
		_, _ = w.Buffer.Write(raw[:keep])
	}
	return n, nil
}
func (system System) Run(ctx context.Context, phase, tool string, args ...string) error {
	if tool != "uci" {
		return errors.New("TOOL_NOT_ALLOWED: 块设备写入必须绑定已核实句柄")
	}
	return lease.Run(ctx, phase, func() error { return system.command(ctx, phase, tool, args, nil, "") })
}
func (System) command(ctx context.Context, phase, tool string, args []string, source *os.File, path string) error {
	if tool != "uci" {
		// CheckIdle drains probes only for its process scan. A new read can
		// arrive afterwards and keep a partition open across BLKPG_DEL_PARTITION.
		// Drain it at the effect boundary and exclude new probes until the child
		// has exited. Identity/usage/lease checks remain mandatory at the caller.
		release, err := blockprobe.Idle(ctx)
		if err != nil {
			return err
		}
		defer release()
	}
	if tool == "clear-header" {
		if source == nil || len(args) != 0 {
			return errors.New("HEADER_CLEAR_ARGUMENTS_INVALID")
		}
		return clearHeader(ctx, source)
	}
	if tool == "clear-btrfs" {
		if source == nil || len(args) != 0 {
			return errors.New("BTRFS_CLEAR_ARGUMENTS_INVALID")
		}
		return clearBtrfsSignatures(ctx, source)
	}
	if tool == "format-ntfs" {
		if source == nil || len(args) != 2 || !dataFilesystemUUID("ntfs", args[0]) || args[1] != path {
			return errors.New("NTFS_FORMAT_ARGUMENTS_INVALID")
		}
		if err := runPinnedTool(ctx, phase, "mkntfs", []string{"-Q", "-F", path}, source, path); err != nil {
			return err
		}
		if err := runPinnedTool(ctx, phase, "ntfslabel", []string{"--new-serial=" + args[0], path}, source, path); err != nil {
			return err
		}
		fields, err := pinnedBlkid(ctx, source)
		if err != nil || fields["TYPE"] != "ntfs" || !strings.EqualFold(fields["UUID"], args[0]) {
			return errors.New("NTFS_FORMAT_RESULT_MISMATCH")
		}
		return nil
	}
	return runPinnedTool(ctx, phase, tool, args, source, path)
}

func runPinnedTool(ctx context.Context, phase, tool string, args []string, source *os.File, path string) error {
	command := exec.CommandContext(ctx, tool)
	lease.Attach(ctx, command)
	arguments := append([]string(nil), args...)
	if source != nil {
		operand := fmt.Sprintf("/proc/self/fd/%d", 3+len(command.ExtraFiles))
		count := 0
		for i, arg := range arguments {
			if arg == path {
				arguments[i] = operand
				count++
			}
		}
		if count != 1 {
			return errors.New("BLOCK_OPERAND_INVALID")
		}
		command.ExtraFiles = append(command.ExtraFiles, source)
	}
	command.Args = append(command.Args, arguments...)
	out := &limitedOutput{}
	command.Stdout = out
	command.Stderr = out
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w; %s", phase, err, strings.TrimSpace(out.String()))
	}
	return nil
}

// Pin before the final identity read; commands receive this descriptor rather
// than reopening the mutable /dev pathname. The open reference also prevents
// a loop source from being rebound while its child command is running.
func (system System) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	expected := intent.Source
	if intent.Request.Action == "unknown-initialize-gpt" {
		proof := intent.Request.UnknownInitialize
		if ctx.Value(editorExecutionKey{}) != true || tool != "parted" || expected.Kind != "md" && expected.Kind != "disk" || proof == nil || proof.DeviceID != expected.ID || proof.EdgeDigest != intent.UnknownDigest || len(args) != 4 || args[0] != "--script" || args[1] != expected.CurrentPath || args[2] != "mklabel" || args[3] != "gpt" || intent.GPTDigest != "" || intent.MBRDigest != "" {
			return errors.New("UNKNOWN_INITIALIZE_COMMAND_INVALID")
		}
	} else if intent.UnknownDigest != "" {
		return errors.New("UNKNOWN_INITIALIZE_SCOPE_INVALID")
	}
	if err := validateWholeDeviceReplacementCommand(ctx, tool, intent, args); err != nil {
		return err
	}
	if err := validateFilesystemReplacementCommand(ctx, tool, intent); err != nil {
		return err
	}
	if err := validateMBRCommand(ctx, tool, intent, args); err != nil {
		return err
	}
	if err := validateEditorFilesystemCommand(ctx, tool, intent, args); err != nil {
		return err
	}
	if err := validateEditorClearCommand(ctx, tool, intent, args); err != nil {
		return err
	}
	if tool != "parted" && tool != "mkfs.ext4" && tool != "mkfs.btrfs" && tool != "mkfs.exfat" && tool != "format-ntfs" && tool != "clear-header" && tool != "clear-btrfs" && tool != "gpt-name" {
		return errors.New("BLOCK_TOOL_NOT_ALLOWED")
	}
	if tool == "gpt-name" && (ctx.Value(editorExecutionKey{}) != true || intent.Request.Action != "ordinary-editor-layout" || (expected.Kind != "disk" && expected.Kind != "md") || intent.GPTDigest == "" || len(args) != 2 || len(intent.Request.Targets) != 1 || intent.Request.Targets[0].Mode != "erase") {
		return errors.New("GPT_NAME_SCOPE_INVALID")
	}
	if tool == "clear-header" && ((intent.Request.Action != "purpose-layout" && intent.Request.Action != "ordinary-editor-layout") || expected.Kind != "partition" || intent.GPTDigest == "" || len(args) != 0) {
		return errors.New("HEADER_CLEAR_SCOPE_INVALID")
	}
	if tool == "clear-header" && (len(intent.Request.Targets) != 1 || intent.Request.Targets[0].ID != expected.ID || intent.Request.Targets[0].Mode != "erase") {
		return errors.New("HEADER_CLEAR_TARGET_MISMATCH")
	}
	return lease.Run(ctx, phase, func() error {
		flags := unix.O_RDWR | unix.O_NOFOLLOW | unix.O_CLOEXEC
		// mke2fs itself opens with EXT2_FLAG_EXCLUSIVE / O_EXCL. A second
		// parent claim makes its busy check reject our own descriptor. Keep
		// its native exclusive claim (single -F); never add -FF to bypass it.
		// Header clearing writes directly through our descriptor instead.
		if ctx.Value(editorExecutionKey{}) == true && (tool == "clear-header" || tool == "clear-btrfs") {
			flags |= unix.O_EXCL
		}
		fd, err := unix.Open(expected.CurrentPath, flags, 0)
		if err != nil {
			return err
		}
		source := os.NewFile(uintptr(fd), expected.CurrentPath)
		defer source.Close()
		var stat unix.Stat_t
		if err = unix.Fstat(fd, &stat); err != nil {
			return err
		}
		majorMinor := strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10) + ":" + strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10)
		if stat.Mode&unix.S_IFMT != unix.S_IFBLK || majorMinor != expected.Details["majorMinor"] {
			return errors.New("SOURCE_DEVICE_CHANGED")
		}
		var bytes uint64
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.BLKGETSIZE64), uintptr(unsafe.Pointer(&bytes)))
		if errno != 0 {
			return errno
		}
		sector, sectorErr := unix.IoctlGetInt(fd, unix.BLKSSZGET)
		wantedSector, parseErr := integer(expected.Details["logicalSectorBytes"])
		if sectorErr != nil || parseErr != nil || sector <= 0 || uint64(sector) != wantedSector {
			return errors.New("SOURCE_SECTOR_CHANGED")
		}
		wanted, err := quantity(expected.Capacity.BlockBytes)
		if err != nil || bytes != wanted {
			return errors.New("SOURCE_CAPACITY_CHANGED")
		}
		snapshot := inventory.New(inventory.SystemHost{}).Snapshot(ctx, true)
		for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
			if !sourceFresh(snapshot, id) {
				return errors.New("SOURCE_UNKNOWN: " + id)
			}
		}
		current, ok := snapshot.Resource(expected.ID)
		if !ok || current.ReadState != inventory.Fresh {
			return errors.New("SOURCE_UNAVAILABLE_AFTER_OPEN")
		}
		if !current.Identity.Reliable || current.Identity.Key != expected.Identity.Key || current.CurrentPath != expected.CurrentPath || current.Details["majorMinor"] != majorMinor {
			return errors.New("SOURCE_IDENTITY_CHANGED_AFTER_OPEN")
		}
		if current.Revision != expected.Revision {
			return errors.New("SOURCE_LAYOUT_CHANGED_AFTER_OPEN")
		}
		if !slices.Equal(current.Mounts, expected.Mounts) {
			return errors.New("SOURCE_MOUNTS_CHANGED_AFTER_OPEN")
		}
		if !slices.Equal(current.Consumers, expected.Consumers) {
			return errors.New("SOURCE_CONSUMERS_CHANGED_AFTER_OPEN")
		}
		if err := verifyBlockScope(snapshot, intent); err != nil {
			return err
		}
		if intent.Request.Action == "unknown-initialize-gpt" {
			proof, err := probeUnknownMetadataFD(ctx, source, bytes)
			if err != nil || proof != intent.UnknownDigest {
				return errors.New("UNKNOWN_INITIALIZE_METADATA_CHANGED_AFTER_OPEN")
			}
		}
		if replacement := intent.Request.WholeDeviceReplacement; replacement != nil {
			fields, probeErr := pinnedBlkid(ctx, source)
			if probeErr != nil || fields["PTTYPE"] != "" || fields["TYPE"] != replacement.Type || !dataFilesystemUUID(replacement.Type, fields["UUID"]) || !strings.EqualFold(fields["UUID"], replacement.UUID) {
				return errors.New("WHOLE_DEVICE_REPLACEMENT_CHANGED_AFTER_OPEN")
			}
		}
		if intent.MBRDigest != "" {
			if err = checkMBRDescriptor(fd, expected, bytes, wantedSector); err != nil {
				return err
			}
			table, err := readMBR(source, wantedSector, bytes)
			if err != nil || table.Digest != intent.MBRDigest {
				return errors.New("MBR_CHANGED_AFTER_OPEN")
			}
			table, err = readMBRFilesystems(ctx, source, table)
			if err != nil {
				return err
			}
			if _, err = checkMBRRebuild(snapshot, current, table, false); err != nil {
				return err
			}
			if err = checkMBRSignature(ctx, source, table); err != nil {
				return err
			}
		}
		if intent.GPTDigest != "" {
			// A partition descriptor sees only its file range. Its parent GPT is
			// separately pinned and checked below; a whole disk can read it directly.
			if expected.Kind != "disk" && expected.Kind != "md" {
				return system.formatPartition(ctx, phase, tool, args, source, intent, snapshot)
			}
			table, err := readGPT(source, wantedSector, bytes)
			if err != nil {
				return err
			}
			if table.Digest != intent.GPTDigest {
				return errors.New("GPT_CHANGED_AFTER_OPEN")
			}
			if tool == "gpt-name" {
				number, err := strconv.ParseUint(args[0], 10, 32)
				if err != nil || number == 0 {
					return errors.New("GPT_NAME_TARGET_INVALID")
				}
				if len(intent.Request.Targets) != 1 {
					return errors.New("GPT_NAME_SCOPE_INVALID")
				}
				target, ok := snapshot.Resource(intent.Request.Targets[0].ID)
				if !ok || target.Kind != "partition" || len(target.Parents) != 1 || target.Parents[0] != expected.ID || target.Details["partitionNumber"] != args[0] {
					return errors.New("GPT_NAME_SCOPE_INVALID")
				}
				release, err := blockprobe.Idle(ctx)
				if err != nil {
					return err
				}
				defer release()
				return writeGPTName(ctx, source, table, uint32(number), args[1])
			}
		}
		if err := system.command(ctx, phase, tool, args, source, expected.CurrentPath); err != nil {
			return err
		}
		if tool == "parted" && ctx.Value(editorExecutionKey{}) == true {
			// Keep the kernel table refresh inside the same hotplug mask and
			// pinned disk lease, before the editor checks new partition nodes.
			return system.command(ctx, "通知内核重读分区表", "partprobe", []string{expected.CurrentPath}, source, expected.CurrentPath)
		}
		return nil
	})
}
func (System) output(ctx context.Context, tool string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return (inventory.SystemHost{}).Output(ctx, tool, args...)
}
func (System) GPT(ctx context.Context, parent inventory.Resource) (GPT, error) {
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return GPT{}, err
	}
	defer release()
	size, sector, err := geometry(parent)
	if err != nil {
		return GPT{}, err
	}
	return ReadGPT(parent.CurrentPath, sector, size)
}
func (system System) mounts(ctx context.Context) ([]inventory.FstabMount, error) {
	raw, err := system.output(ctx, "uci", "-q", "export", "fstab")
	if err != nil {
		return nil, errors.New("FSTAB_READ_FAILED: 无法核对开机挂载配置")
	}
	mounts, err := inventory.ParseFstab(raw)
	if err != nil {
		return nil, errors.New("FSTAB_INVALID: 无法完整解析开机挂载配置")
	}
	return mounts, nil
}
func contains(values []string, value string) bool {
	for _, candidate := range values {
		if strings.EqualFold(candidate, value) {
			return true
		}
	}
	return false
}
func (system System) CheckMount(ctx context.Context, intent MountIntent) error {
	if err := system.checkPendingFstab(ctx); err != nil {
		return err
	}
	path := intent.Target
	if intent.Mounted {
		path = filepath.Dir(path)
	}
	for {
		directory, err := safeDirectory(path, false)
		if err == nil {
			directory.Close()
			break
		}
		if !os.IsNotExist(err) || path == "/mnt" {
			return fmt.Errorf("MOUNT_PATH_PERMISSIONS: %w", err)
		}
		path = filepath.Dir(path)
	}

	mounts, err := system.mounts(ctx)
	if err != nil {
		return err
	}
	return validateFstabMounts(mounts, intent)
}

func validateFstabMounts(mounts []inventory.FstabMount, intent MountIntent) error {
	sameUUID := 0
	for _, mount := range mounts {
		if intent.UUID != "" && strings.EqualFold(mount.UUID, intent.UUID) {
			sameUUID++
			if intent.RestoreOnly && mount.Target != intent.Target {
				return errors.New("APP_MOUNT_POSITION: 应用已引用原UUID挂载位置；此处只可恢复原位置，迁移请从归属模块操作")
			}
			if strings.Contains(","+mount.Options+",", ",noauto,") {
				return errors.New("FSTAB_NOAUTO: 现有配置禁止自动挂载，请先在系统挂载设置核对")
			}
			if strings.Contains(","+mount.Options+",", ",ro,") {
				return errors.New("FSTAB_READ_ONLY: 已有只读挂载配置，请先在系统挂载设置核对")
			}
			if mount.Device != "" || mount.Label != "" {
				return errors.New("FSTAB_SOURCE_AMBIGUOUS: 该挂载同时配置多种来源，请先在系统挂载设置处理")
			}
		}
		if mount.Enabled == "0" {
			continue
		}
		if mount.Device != "" && mount.Device == intent.Source {
			return errors.New("FSTAB_DEVICE_REFERENCE: 已有按盘符挂载配置，请先改为唯一UUID后重试")
		}
		if mount.Target == intent.Target && !strings.EqualFold(mount.UUID, intent.UUID) && !contains(intent.ReplacedUUIDs, mount.UUID) {
			return errors.New("FSTAB_TARGET_CONFLICT: 此目录已预留给另一文件系统，不能覆盖其开机挂载")
		}
	}
	if intent.RestoreOnly && !intent.Mounted && sameUUID == 0 {
		return errors.New("APP_MOUNT_SOURCE_UNKNOWN: 应用来源缺少可核对的UUID挂载绑定")
	}
	if sameUUID > 1 {
		return errors.New("FSTAB_UUID_DUPLICATE: 同一UUID有多份挂载配置，请先合并")
	}
	return nil
}

var uuidPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func (system System) Fstab(ctx context.Context, uuid, target string, enabled bool) error {
	if !uuidPattern.MatchString(uuid) {
		return errors.New("UUID_INVALID")
	}
	if enabled {
		if err := mountPath(target); err != nil {
			return err
		}
		if err := system.CheckMount(ctx, MountIntent{UUID: uuid, Target: target, Mounted: true}); err != nil {
			return err
		}
	}
	return updateFstabFile(ctx, "/etc/config", uuid, target, enabled, system.checkPendingFstab)
}

// ConfigureMount persists a complete UUID mount policy even when disabled.
// Fstab(false) remains the legacy disable-only operation.
func (system System) ConfigureMount(ctx context.Context, uuid, target string, enabled bool) error {
	if !uuidPattern.MatchString(uuid) {
		return errors.New("UUID_INVALID")
	}
	if err := mountPath(target); err != nil {
		return err
	}
	if err := system.CheckMount(ctx, MountIntent{UUID: uuid, Target: target, Mounted: true}); err != nil {
		return err
	}
	return configureMountFile(ctx, "/etc/config", uuid, target, enabled, system.checkPendingFstab)
}

// ReleaseMountPolicy removes the exact UUID policy after the owning workflow
// has proven that the filesystem is offline and no application uses it.
func (system System) ReleaseMountPolicy(ctx context.Context, uuid, target string) error {
	if !uuidPattern.MatchString(uuid) {
		return errors.New("UUID_INVALID")
	}
	if err := mountPath(target); err != nil {
		return err
	}
	if err := removeMountFile(ctx, "/etc/config", uuid, target, system.checkPendingFstab); err != nil {
		return err
	}
	return system.CheckNoFstabUUID(ctx, uuid)
}

func (system System) CheckNoFstabUUID(ctx context.Context, uuid string) error {
	mounts, err := system.mounts(ctx)
	if err != nil {
		return err
	}
	for _, mount := range mounts {
		if strings.EqualFold(mount.UUID, uuid) {
			return errors.New("FSTAB_RELEASE_VERIFY_FAILED")
		}
	}
	return nil
}

func (system System) ConfigureFilesystemMount(ctx context.Context, uuid, target string, enabled bool, filesystem string) error {
	if filesystem != "btrfs" && filesystem != "exfat" && filesystem != "ntfs" || !dataFilesystemUUID(filesystem, uuid) {
		return errors.New("UUID_INVALID")
	}
	if err := mountPath(target); err != nil {
		return err
	}
	if err := system.CheckMount(ctx, MountIntent{UUID: uuid, Target: target, Mounted: true}); err != nil {
		return err
	}
	_, err := writeFstabFileType(ctx, "/etc/config", uuid, target, enabled, fstabPolicy, filesystem, system.checkPendingFstab)
	return err
}

func (system System) CheckFilesystemFstabMode(ctx context.Context, uuid, path string, enabled bool, filesystem string) error {
	mounts, err := system.mounts(ctx)
	if err != nil {
		return err
	}
	expected := "0"
	if enabled {
		expected = "1"
	}
	fstype := filesystem
	if filesystem == "ntfs" {
		fstype = "ntfs3"
	}
	matches := 0
	for _, mount := range mounts {
		if strings.EqualFold(mount.UUID, uuid) {
			if mount.Target != path || mount.Enabled != expected || mount.Filesystem != fstype || mount.Device != "" || mount.Label != "" {
				return errors.New("FSTAB_VERIFY_FAILED")
			}
			matches++
		}
	}
	if matches != 1 {
		return errors.New("FSTAB_VERIFY_FAILED")
	}
	return nil
}

// EnsureNoAutoMount disables existing UUID bindings without changing their
// targets/options. A missing binding gets a disabled fallback, never a mount
// or directory. This also covers the platform's earlier port-mount hook.
func (system System) EnsureNoAutoMount(ctx context.Context, uuid, target string) (bool, error) {
	if !uuidPattern.MatchString(uuid) {
		return false, errors.New("UUID_INVALID")
	}
	return system.ensureNoAutoMount(ctx, uuid, target, "ext4")
}

// Explicit MBR rebuilds may disable a verified original data UUID. This never
// enables or mounts a non-EXT4 filesystem through the ordinary EXT4 API.
func (system System) EnsureNoAutoMountFilesystem(ctx context.Context, uuid, target, filesystem string) (bool, error) {
	if !dataFilesystemUUID(filesystem, uuid) {
		return false, errors.New("UUID_INVALID")
	}
	return system.ensureNoAutoMount(ctx, uuid, target, filesystem)
}

func (system System) ensureNoAutoMount(ctx context.Context, uuid, target, filesystem string) (bool, error) {
	if err := mountPath(target); err != nil {
		return false, err
	}
	created, err := ensureDisabledDataMountFile(ctx, "/etc/config", uuid, target, filesystem, system.checkPendingFstab)
	if err != nil {
		return false, err
	}
	mounts, err := system.mounts(ctx)
	if err != nil {
		return false, err
	}
	matches := 0
	for _, m := range mounts {
		if strings.EqualFold(m.UUID, uuid) {
			matches++
			if m.Enabled != "0" || created && m.Target != target {
				return false, errors.New("FSTAB_VERIFY_FAILED")
			}
		}
	}
	if matches == 0 {
		return false, errors.New("FSTAB_VERIFY_FAILED")
	}
	return created, nil
}

func (system System) checkPendingFstab(ctx context.Context) error {
	raw, err := system.output(ctx, "uci", "-q", "changes", "fstab")
	if err != nil {
		return errors.New("FSTAB_PENDING_UNKNOWN: 无法核对未提交的挂载变更")
	}
	if strings.TrimSpace(string(raw)) != "" {
		return errors.New("FSTAB_PENDING_CHANGES: 请先处理系统挂载设置中尚未提交的变更")
	}
	return nil
}

// Root association release also needs this existing no-pending-change rule;
// it never commits, disables or discards another writer's configuration.
func (system System) CheckNoPendingFstab(ctx context.Context) error {
	return system.checkPendingFstab(ctx)
}
func (system System) CheckFstab(ctx context.Context, uuid, path string) error {
	return system.CheckFstabMode(ctx, uuid, path, true)
}

func (system System) CheckFstabMode(ctx context.Context, uuid, path string, enabled bool) error {
	mounts, err := system.mounts(ctx)
	if err != nil {
		return err
	}
	matches := 0
	expected := "0"
	if enabled {
		expected = "1"
	}
	for _, mount := range mounts {
		if mount.Enabled != "0" && mount.Target == path && !strings.EqualFold(mount.UUID, uuid) {
			return errors.New("FSTAB_TARGET_CONFLICT")
		}
		if strings.EqualFold(mount.UUID, uuid) {
			if mount.Target != path || mount.Enabled != expected || mount.Device != "" || mount.Label != "" {
				return errors.New("FSTAB_VERIFY_FAILED")
			}
			matches++
		}
	}
	if matches != 1 {
		return errors.New("FSTAB_VERIFY_FAILED")
	}
	return nil
}

// Walk directory components with openat/O_NOFOLLOW; the returned descriptor pins
// the target even if a path is renamed after validation. No chmod/chown occurs.
func safeDirectory(path string, create bool) (*os.File, error) {
	if path != "/mnt" {
		if err := mountPath(path); err != nil {
			return nil, err
		}
	}
	if filepath.Clean(path) != path || strings.ContainsAny(path, "\x00\r\n") {
		return nil, errors.New("MOUNT_PATH_INVALID")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for index, part := range parts {
		child, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr == unix.ENOENT && create {
			if err = unix.Mkdirat(fd, part, 0755); err != nil && err != unix.EEXIST {
				unix.Close(fd)
				return nil, err
			}
			child, openErr = unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		}
		if openErr != nil {
			unix.Close(fd)
			return nil, openErr
		}
		var stat unix.Stat_t
		err = unix.Fstat(child, &stat)
		stickyParent := stat.Uid == 0 && stat.Mode&unix.S_ISVTX != 0 && (index < len(parts)-1 || path == "/mnt")
		if err != nil || (stat.Mode&0022 != 0 && !stickyParent) || (stat.Uid != 0 && stat.Uid != uint32(os.Geteuid())) {
			unix.Close(child)
			unix.Close(fd)
			return nil, errors.New("MOUNT_PATH_PERMISSIONS: 路径不能由其他用户替换或写入")
		}
		unix.Close(fd)
		fd = child
	}
	return os.NewFile(uintptr(fd), path), nil
}
func (system System) Mount(ctx context.Context, resource inventory.Resource, path string) error {
	return system.mount(ctx, resource, path, "ext4", nil)
}
func (system System) MountFilesystem(ctx context.Context, resource inventory.Resource, path string, binding writeguard.FilesystemBinding) error {
	if binding.Filesystem != "" {
		return errors.New("EXT4_MOUNT_BINDING_REQUIRED")
	}
	return system.mount(ctx, resource, path, "ext4", &binding)
}
func (system System) MountEditorFilesystem(ctx context.Context, resource inventory.Resource, path, filesystem string) error {
	if filesystem != "btrfs" && filesystem != "exfat" && filesystem != "ntfs" {
		return errors.New("EDITOR_FILESYSTEM_MOUNT_UNSUPPORTED")
	}
	if resource.Capacity.BlockBytes == nil || resource.Details["filesystemUUID"] == "" {
		return errors.New("EDITOR_FILESYSTEM_IDENTITY_REQUIRED")
	}
	binding := writeguard.FilesystemBinding{
		Filesystem: filesystem,
		UUID:       resource.Details["filesystemUUID"],
		Path:       resource.CurrentPath,
		MajorMinor: resource.Details["majorMinor"],
		Bytes:      *resource.Capacity.BlockBytes,
	}
	return system.mount(ctx, resource, path, filesystem, &binding)
}
func (system System) MountExistingFilesystem(ctx context.Context, resource inventory.Resource, path string, binding writeguard.FilesystemBinding) error {
	if resource.Kind != "partition" || binding.BlockID != resource.ID || binding.Path != resource.CurrentPath || (binding.Filesystem != "btrfs" && binding.Filesystem != "exfat" && binding.Filesystem != "ntfs") || !dataFilesystemUUID(binding.Filesystem, binding.UUID) {
		return errors.New("FILESYSTEM_MOUNT_BINDING_INVALID")
	}
	return system.mount(ctx, resource, path, binding.Filesystem, &binding)
}
func (system System) mount(ctx context.Context, resource inventory.Resource, path, filesystem string, binding *writeguard.FilesystemBinding) error {
	if err := mountPath(path); err != nil {
		return err
	}
	target, err := safeDirectory(path, true)
	if err != nil {
		return err
	}
	defer target.Close()
	return system.mountFilesystemAt(ctx, resource, target, filesystem, binding)
}

// MountFilesystemAt shares pinned EXT4 validation with ordinary mounting. The
// owning module must supply a trusted target FD and its fixed path policy;
// this entry does not broaden the generic /mnt destination policy.
func (system System) MountFilesystemAt(ctx context.Context, resource inventory.Resource, target *os.File, binding writeguard.FilesystemBinding) error {
	if binding.Filesystem != "" {
		return errors.New("EXT4_MOUNT_BINDING_REQUIRED")
	}
	return system.mountFilesystemAt(ctx, resource, target, "ext4", &binding)
}
func (System) mountFilesystemAt(ctx context.Context, resource inventory.Resource, target *os.File, filesystem string, binding *writeguard.FilesystemBinding) error {
	if filesystem != "ext4" && filesystem != "btrfs" && filesystem != "exfat" && filesystem != "ntfs" {
		return errors.New("FILESYSTEM_MOUNT_UNSUPPORTED")
	}
	return lease.Run(ctx, "挂载已核实的"+strings.ToUpper(filesystem)+"文件系统", func() error {
		if target == nil {
			return errors.New("MOUNT_TARGET_UNVERIFIED")
		}
		info, err := target.Stat()
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("MOUNT_TARGET_UNVERIFIED")
		}
		location, err := appmount.Location(target)
		if err != nil {
			return err
		}
		if location.Target == target.Name() {
			return errors.New("MOUNT_TARGET_OCCUPIED: 不覆盖已有挂载")
		}
		if err = checkEmptyMountTarget(target); err != nil {
			return err
		}
		fd, err := unix.Open(resource.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		var stat unix.Stat_t
		if err = unix.Fstat(fd, &stat); err != nil {
			return err
		}
		if stat.Mode&unix.S_IFMT != unix.S_IFBLK {
			return errors.New("SOURCE_NOT_BLOCK_DEVICE")
		}
		actual := strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10) + ":" + strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10)
		if actual != resource.Details["majorMinor"] {
			return errors.New("SOURCE_DEVICE_CHANGED")
		}
		if binding != nil {
			if err = validatePinnedFilesystem(ctx, fd, resource, *binding); err != nil {
				return err
			}
		}
		mountType := filesystem
		if filesystem == "ntfs" {
			mountType = "ntfs3"
		}
		return unix.Mount(fmt.Sprintf("/proc/self/fd/%d", fd), fmt.Sprintf("/proc/self/fd/%d", target.Fd()), mountType, unix.MS_NOATIME, "")
	})
}

func checkEmptyMountTarget(directory interface{ Readdirnames(int) ([]string, error) }) error {
	names, err := directory.Readdirnames(1)
	if len(names) > 0 {
		return errors.New("MOUNT_TARGET_NOT_EMPTY")
	}
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("MOUNT_TARGET_UNVERIFIED: 无法确认挂载目录为空: %w", err)
	}
	return nil
}
func (system System) Unmount(ctx context.Context, path string) error {
	return system.unmount(ctx, inventory.Resource{}, path, nil)
}
func (system System) UnmountFilesystem(ctx context.Context, resource inventory.Resource, path string, binding writeguard.FilesystemBinding) error {
	return system.unmount(ctx, resource, path, &binding)
}
func (System) unmount(ctx context.Context, resource inventory.Resource, path string, binding *writeguard.FilesystemBinding) error {
	return lease.Run(ctx, "卸载实际文件系统", func() error {
		if err := mountPath(path); err != nil {
			return err
		}
		parent, err := safeDirectory(filepath.Dir(path), false)
		if err != nil {
			return err
		}
		defer parent.Close()
		leaf := filepath.Base(path)
		if leaf == "." || leaf == ".." || strings.Contains(leaf, "/") {
			return errors.New("MOUNT_PATH_INVALID")
		}
		if binding != nil {
			fd, err := unix.Open(resource.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if err != nil {
				return err
			}
			defer unix.Close(fd)
			if err = validatePinnedFilesystem(ctx, fd, resource, *binding); err != nil {
				return err
			}
			raw, err := os.ReadFile("/proc/self/mountinfo")
			if err != nil {
				return err
			}
			if binding.MountRecords == "" || inventory.MountRecords(raw, binding.MajorMinor) != binding.MountRecords {
				return errors.New("MOUNT_RECORD_CHANGED")
			}
		}
		return syscall.Unmount(fmt.Sprintf("/proc/self/fd/%d/%s", parent.Fd(), leaf), unix.UMOUNT_NOFOLLOW)
	})
}

func (system System) ValidateFormat(ctx context.Context, bytes uint64) error {
	if bytes/4096 < 4096 {
		return errors.New("EXT4_SIZE_UNSUPPORTED: 已验证的4 KiB块EXT4文件区至少16 MiB")
	}
	if _, err := system.output(ctx, "mkfs.ext4", "-n", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1", "/dev/null", strconv.FormatUint(bytes/4096, 10)); err != nil {
		return errors.New("EXT4_GEOMETRY_UNSUPPORTED: 格式化工具的无写预演未通过；尚未修改磁盘")
	}
	return nil
}

// A partition is the write target, while its parent GPT defines the approved
// range. Hold both descriptors through dispatch and compare the parent's raw
// primary/backup tables against the digest bound by the workflow.
func (system System) formatPartition(ctx context.Context, phase, tool string, args []string, source *os.File, intent BlockIntent, snapshot inventory.Snapshot) error {
	parent, err := parentDisk(snapshot, intent.Source)
	if err != nil {
		return err
	}
	size, sector, err := geometry(parent)
	if err != nil {
		return err
	}
	fd, err := unix.Open(parent.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), parent.CurrentPath)
	defer file.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return err
	}
	actual := strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10) + ":" + strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10)
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK || actual != parent.Details["majorMinor"] {
		return errors.New("GPT_PARENT_CHANGED_AFTER_OPEN")
	}
	table, err := readGPT(file, sector, size)
	if err != nil {
		return err
	}
	if table.Digest != intent.GPTDigest {
		return errors.New("GPT_CHANGED_AFTER_OPEN")
	}
	if p := intent.Request.FilesystemReplacement; p != nil {
		fields, err := pinnedBlkid(ctx, source)
		if err != nil || fields["PTTYPE"] != "" || fields["TYPE"] != p.Type || !dataFilesystemUUID(p.Type, fields["UUID"]) || !strings.EqualFold(fields["UUID"], p.UUID) {
			return errors.New("FILESYSTEM_REPLACEMENT_CHANGED_AFTER_OPEN")
		}
	}
	if intent.ClearFilesystemUUID != "" {
		fields, err := pinnedBlkid(ctx, source)
		if err != nil || fields["PTTYPE"] != "" || fields["TYPE"] != "btrfs" || !strings.EqualFold(fields["UUID"], intent.ClearFilesystemUUID) {
			return errors.New("EDITOR_CLEAR_SOURCE_CHANGED_AFTER_OPEN")
		}
	}
	return system.command(ctx, phase, tool, args, source, intent.Source.CurrentPath)
}

func verifyBlockScope(snapshot inventory.Snapshot, intent BlockIntent) error {
	if intent.UsageRevision != "" && snapshot.UsageRevision != intent.UsageRevision {
		return errors.New("BLOCK_USAGE_CHANGED_AFTER_OPEN")
	}
	check, err := writeguard.Evaluate(snapshot, intent.Request, true)
	if err != nil {
		return err
	}
	if intent.Fingerprint == "" || check.Fingerprint != intent.Fingerprint {
		return errors.New("BLOCK_SCOPE_CHANGED_AFTER_OPEN")
	}
	return nil
}
