package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

func inspectCommitView(ctx context.Context, root ownership.SandboxRoot, registry ownership.Registry, expected RuntimeIdentity, current, base, rom *os.File) (string, error) {
	layers := []baseViewLayer{{base, true}, {rom, false}}
	directories := []*os.File{base, rom}
	if current != nil {
		layers = append([]baseViewLayer{{current, true}}, layers...)
		directories = append([]*os.File{current}, directories...)
	}
	raw, err := readResetMountFile(ctx, layers)
	if err != nil {
		return "", err
	}
	if err = resetMountRegistry(raw, root, registry); err != nil {
		return "", err
	}
	names, err := runtimeStartupNames(directories...)
	if err != nil {
		return "", err
	}
	if err = compareRuntimeLayers(ctx, expected, layers, names); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// Read-only qualification of the actual current configuration, deliberately
// without the reset operation's current==base condition. The full bytes remain
// local; only their commitment crosses the signed plan boundary.
func InspectCommitCurrent(ctx context.Context, root ownership.SandboxRoot, registry ownership.Registry, expected RuntimeIdentity, early bool) (string, error) {
	return inspectFixedCommitView(ctx, root, registry, expected, early, true)
}

func inspectFixedCommitView(ctx context.Context, root ownership.SandboxRoot, registry ownership.Registry, expected RuntimeIdentity, early, currentView bool) (string, error) {
	if !lease.Held(ctx) {
		return "", errors.New("ROOT_COMMIT_HOST_LEASE_REQUIRED")
	}
	fw, err := Audit(early)
	if err != nil {
		return "", err
	}
	if !fw.RootCommitCapable() || fw.ID() != root.FirmwareID {
		return "", errors.New("ROOT_COMMIT_BOOT_UNAVAILABLE")
	}
	base, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return "", err
	}
	defer base.Close()
	romPath, currentPath := "/rom", "/ext_overlay/upper"
	if early {
		romPath, currentPath = "/", Stage+"/upper"
	}
	fd, err := unix.Open(romPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	rom := os.NewFile(uintptr(fd), "immutable-commit-view")
	defer rom.Close()
	if err = immutableRuntimeMount(fd); err != nil {
		return "", err
	}
	var current *os.File
	if currentView {
		current, err = appmount.Open(currentPath, false)
		if err != nil {
			return "", err
		}
		defer current.Close()
	}
	digest, err := inspectCommitView(ctx, root, registry, expected, current, base, rom)
	if err != nil || early || !currentView {
		return digest, err
	}
	raw, err := readResetMergedMountFile(ctx)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != digest {
		return "", errors.New("ROOT_COMMIT_CURRENT_VIEW_CHANGED")
	}
	return digest, nil
}
