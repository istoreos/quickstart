package ext4

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

// EditorResiduals probes each future partition as a bounded view of the pinned
// parent disk. It is read-only and deliberately runs before any table write.
func (System) EditorResiduals(ctx context.Context, disk inventory.Resource, bounds []Bounds) ([]EditorResidual, error) {
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	size, sector, err := geometry(disk)
	if err != nil || (disk.Kind != "disk" && disk.Kind != "md") || inventory.MDLayoutIssue(disk) != "" || !disk.Identity.Reliable || disk.Identity.Key == "" {
		return nil, errors.New("EDITOR_RESIDUAL_SOURCE_UNKNOWN")
	}
	fd, err := unix.Open(disk.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), disk.CurrentPath)
	defer file.Close()
	if err = checkMBRDescriptor(fd, disk, size, sector); err != nil {
		return nil, err
	}
	result := []EditorResidual{}
	for _, bound := range bounds {
		if bound.End < bound.Start || bound.Start > ^uint64(0)/sector {
			return nil, errors.New("EDITOR_RESIDUAL_RANGE_INVALID")
		}
		offset := bound.Start * sector
		sectors := bound.End - bound.Start + 1
		if sectors > ^uint64(0)/sector {
			return nil, errors.New("EDITOR_RESIDUAL_RANGE_INVALID")
		}
		length := sectors * sector
		if offset >= size || length > size-offset {
			return nil, errors.New("EDITOR_RESIDUAL_RANGE_INVALID")
		}
		fields, found, e := probeFilesystemRange(ctx, file, offset, length)
		if e != nil {
			return nil, e
		}
		if found {
			result = append(result, EditorResidual{Bounds: bound, Filesystem: fields["TYPE"], UUID: fields["UUID"]})
		}
	}
	return result, nil
}

func editorResidualBounds(operations []EditorOperation) []Bounds {
	bounds := []Bounds{}
	for _, operation := range operations {
		if operation.Kind == "create" {
			bounds = append(bounds, operation.Bounds)
		}
	}
	return bounds
}

// normalizeEditorResiduals rejects evidence that cannot identify exactly one
// supported filesystem in one reviewed future-partition range. UUID uniqueness
// is global because OpenWrt fstab and block hotplug identify filesystems by UUID.
func normalizeEditorResiduals(residuals []EditorResidual, bounds []Bounds) (map[Bounds]EditorResidual, error) {
	allowed := map[Bounds]bool{}
	for _, bound := range bounds {
		allowed[bound] = true
	}
	byBounds := map[Bounds]EditorResidual{}
	byUUID := map[string]bool{}
	for _, residual := range residuals {
		if (residual.Filesystem != "ext4" && residual.Filesystem != "btrfs") || residual.UUID == "" || residual.Bounds.End < residual.Bounds.Start || residual.Filesystem == "btrfs" && !dataFilesystemUUID("btrfs", residual.UUID) {
			return nil, errors.New("EDITOR_RESIDUAL_UNSUPPORTED: 检测到尚未支持处理的旧文件系统签名")
		}
		if !allowed[residual.Bounds] {
			return nil, errors.New("EDITOR_RESIDUAL_AMBIGUOUS")
		}
		if _, exists := byBounds[residual.Bounds]; exists {
			return nil, errors.New("EDITOR_RESIDUAL_AMBIGUOUS")
		}
		uuid := strings.ToLower(residual.UUID)
		if byUUID[uuid] {
			return nil, errors.New("EDITOR_RESIDUAL_UUID_DUPLICATE: 检测到重复的旧文件系统UUID")
		}
		byUUID[uuid] = true
		byBounds[residual.Bounds] = residual
	}
	return byBounds, nil
}

func plannedEditorResiduals(operations []EditorOperation) map[Bounds]EditorResidual {
	expected := map[Bounds]EditorResidual{}
	for _, operation := range operations {
		if operation.Residual != nil {
			expected[operation.Bounds] = *operation.Residual
		}
	}
	return expected
}

func sameEditorResiduals(expected, actual map[Bounds]EditorResidual) bool {
	if len(actual) != len(expected) {
		return false
	}
	for bounds, residual := range actual {
		planned, exists := expected[bounds]
		if !exists || planned.Filesystem != residual.Filesystem || !strings.EqualFold(planned.UUID, residual.UUID) {
			return false
		}
	}
	return true
}

func probeFilesystemRange(ctx context.Context, file *os.File, offset, size uint64) (map[string]string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "blkid", "-p", "-u", "filesystem", "-o", "export", "-O", strconv.FormatUint(offset, 10), "-S", strconv.FormatUint(size, 10), "/proc/self/fd/3")
	command.ExtraFiles = []*os.File{file}
	raw, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 2 && len(raw) == 0 {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("EDITOR_RESIDUAL_PROBE_FAILED: %w", err)
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || value == "" || fields[key] != "" {
			return nil, false, errors.New("EDITOR_RESIDUAL_AMBIGUOUS")
		}
		fields[key] = value
	}
	if fields["TYPE"] == "" {
		return nil, false, errors.New("EDITOR_RESIDUAL_AMBIGUOUS")
	}
	return fields, true, nil
}
