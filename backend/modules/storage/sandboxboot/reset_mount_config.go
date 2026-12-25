package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const resetMountUnknown = "ROOT_RESET_MOUNT_CONFIG_UNKNOWN: 无法核实独立挂载配置，当前不执行重置；原卷、配置和恢复点保留"
const resetMountDifferent = "ROOT_RESET_MOUNT_CONFIG_CHANGED: 独立存储的挂载配置与基础系统不同，重置后可能无法自动挂载；当前不执行重置"

// Only a digest crosses the plan/journal boundary. The complete trusted file
// must match; even unknown option changes stop reset rather than being dropped
// by a reduced mount projection. This never stores credentials or edits UCI.
type ResetMountConfig struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

func (p ResetMountConfig) Valid() bool { return p.Version == 1 && digestPattern.MatchString(p.SHA256) }

func readResetMountFile(ctx context.Context, layers []baseViewLayer) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	node, mutable, err := baseLayerNode("etc/config/fstab", layers)
	if err != nil {
		return nil, errors.New(resetMountUnknown)
	}
	defer node.Close()
	return readResetMountDescriptor(ctx, node, mutable)
}

func readResetMountDescriptor(ctx context.Context, node *os.File, rawOverlay bool) ([]byte, error) {
	var before, after unix.Stat_t
	if unix.Fstat(int(node.Fd()), &before) != nil || before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != uint32(os.Geteuid()) || before.Mode&0022 != 0 || before.Size <= 0 || before.Size > 256*1024 {
		return nil, errors.New(resetMountUnknown)
	}
	f, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", node.Fd()))
	if err != nil {
		return nil, errors.New(resetMountUnknown)
	}
	defer f.Close()
	if rawOverlay && transparentRuntimeDirectory(int(f.Fd())) != nil {
		return nil, errors.New(resetMountUnknown)
	}
	raw, err := io.ReadAll(io.LimitReader(f, 256*1024+1))
	if err != nil || unix.Fstat(int(f.Fd()), &after) != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Mode != after.Mode || before.Size != after.Size || before.Mtim != after.Mtim || before.Ctim != after.Ctim || int64(len(raw)) != before.Size {
		return nil, errors.New(resetMountUnknown)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if inventory.ValidateFstabSyntax(raw) != nil {
		return nil, errors.New(resetMountUnknown)
	}
	return raw, nil
}

func resetMountRegistry(raw []byte, root ownership.SandboxRoot, registry ownership.Registry) error {
	mounts, err := inventory.ParseFstab(raw)
	if err != nil {
		return errors.New(resetMountUnknown)
	}
	for _, v := range registry.Volumes {
		if v.UUID == root.Volume.UUID || v.Purpose != "generic" || v.MountPoint == "" && !v.AutoMount {
			continue
		}
		if v.State != "ready" || v.FSUUID == "" || v.MountPoint == "" {
			return errors.New(resetMountUnknown)
		}
		matches := []inventory.FstabMount{}
		for _, m := range mounts {
			if strings.EqualFold(m.UUID, v.FSUUID) {
				matches = append(matches, m)
			}
		}
		if len(matches) != 1 || matches[0].Target != v.MountPoint || matches[0].Enabled != "0" && matches[0].Enabled != "1" || (matches[0].Enabled == "1") != v.AutoMount || matches[0].Device != "" || matches[0].Label != "" {
			return errors.New(resetMountUnknown)
		}
	}
	return nil
}

func compareResetMountConfig(ctx context.Context, current, base []baseViewLayer, root ownership.SandboxRoot, registry ownership.Registry) (ResetMountConfig, error) {
	var empty ResetMountConfig
	a, err := readResetMountFile(ctx, current)
	if err != nil {
		return empty, err
	}
	b, err := readResetMountFile(ctx, base)
	if err != nil {
		return empty, err
	}
	first, second := sha256.Sum256(a), sha256.Sum256(b)
	if first != second {
		return empty, errors.New(resetMountDifferent)
	}
	if err = resetMountRegistry(a, root, registry); err != nil {
		return empty, err
	}
	return ResetMountConfig{Version: 1, SHA256: hex.EncodeToString(first[:])}, nil
}

// Fixed actual views only. early runs after the sole owner mounted/proved Stage;
// it reads the original upper over the same base/ROM without mounting a view.
// The mutable backend path does not accept an HTTP-supplied root or filename.
func InspectResetMountConfig(ctx context.Context, root ownership.SandboxRoot, registry ownership.Registry, early bool) (ResetMountConfig, error) {
	var empty ResetMountConfig
	fw, err := Audit(early)
	if err != nil || fw.ID() != root.FirmwareID {
		return empty, errors.New(resetMountUnknown)
	}
	base, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return empty, errors.New(resetMountUnknown)
	}
	defer base.Close()
	romPath := "/rom"
	if early {
		romPath = "/"
	}
	fd, err := unix.Open(romPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return empty, errors.New(resetMountUnknown)
	}
	rom := os.NewFile(uintptr(fd), "immutable-mount-config-root")
	defer rom.Close()
	if immutableRuntimeMount(fd) != nil {
		return empty, errors.New(resetMountUnknown)
	}
	currentPath := "/ext_overlay/upper"
	if early {
		currentPath = Stage + "/upper"
	}
	current, err := appmount.Open(currentPath, false)
	if err != nil {
		return empty, errors.New(resetMountUnknown)
	}
	defer current.Close()
	if transparentRuntimeDirectory(int(current.Fd())) != nil {
		return empty, errors.New(resetMountUnknown)
	}
	baseLayers := []baseViewLayer{{base, true}, {rom, false}}
	currentLayers := append([]baseViewLayer{{current, true}}, baseLayers...)
	proof, err := compareResetMountConfig(ctx, currentLayers, baseLayers, root, registry)
	if err != nil || early {
		return proof, err
	}
	// Kernel merged views hide their private overlay xattrs (EOPNOTSUPP).
	// Qualify opacity/whiteouts on the actual raw layers above, then separately
	// prove the live merged file is on the root mount and has identical bytes.
	// A bind mount or symlink cannot stand in for this fixed configuration.
	raw, err := readResetMergedMountFile(ctx)
	if err != nil {
		return empty, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != proof.SHA256 {
		return empty, errors.New(resetMountDifferent)
	}
	return proof, nil
}

func readResetMergedMountFile(ctx context.Context) ([]byte, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New(resetMountUnknown)
	}
	defer unix.Close(fd)
	mount, err := resetMountID(fd, "")
	if err != nil {
		return nil, errors.New(resetMountUnknown)
	}
	dir, err := appmount.Open("/etc/config", false)
	if err != nil {
		return nil, errors.New(resetMountUnknown)
	}
	defer dir.Close()
	if runtimeNodeMount(int(dir.Fd()), mount) != nil {
		return nil, errors.New(resetMountUnknown)
	}
	file, err := unix.Openat(int(dir.Fd()), "fstab", unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New(resetMountUnknown)
	}
	node := os.NewFile(uintptr(file), "actual-merged-mount-config")
	defer node.Close()
	if runtimeNodeMount(file, mount) != nil {
		return nil, errors.New(resetMountUnknown)
	}
	return readResetMountDescriptor(ctx, node, false)
}
