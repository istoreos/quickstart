package sandboxapp

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// Read effective base configuration and pending UCI state without committing or
// disabling anything. Release itself never runs a filesystem or boot command.
func (n Native) CheckRelease(ctx context.Context, root ownership.SandboxRoot) (string, error) {
	if err := n.CheckMaintenance(ctx, root); err != nil {
		return "", err
	}
	if err := (ext4.System{}).CheckNoPendingFstab(ctx); err != nil {
		return "", err
	}
	parent, err := appmount.Open("/etc/config", false)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	fd, err := unix.Openat(int(parent.Fd()), "fstab", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), "fstab")
	defer f.Close()
	var before, after unix.Stat_t
	if unix.Fstat(fd, &before) != nil || before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != uint32(os.Geteuid()) || before.Mode&0022 != 0 || before.Size < 0 || before.Size > 256*1024 {
		return "", errors.New("SANDBOX_RELEASE_STARTUP_CONFIG_UNTRUSTED")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 256*1024+1))
	if err != nil {
		return "", err
	}
	if unix.Fstat(fd, &after) != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Size != after.Size || before.Mtim != after.Mtim || before.Ctim != after.Ctim || len(raw) > 256*1024 {
		return "", errors.New("SANDBOX_RELEASE_STARTUP_CONFIG_CHANGED")
	}
	if err = checkReleaseStartup(raw, root); err != nil {
		return "", err
	}
	return digest(raw), nil
}

func checkReleaseStartup(raw []byte, root ownership.SandboxRoot) error {
	mounts, err := inventory.ParseFstab(raw)
	if err != nil {
		return err
	}
	aliases := map[string]bool{"/dev/" + root.Pool.VGName + "/" + root.Volume.Name: true, "/dev/mapper/" + strings.ReplaceAll(root.Pool.VGName, "-", "--") + "-" + strings.ReplaceAll(root.Volume.Name, "-", "--"): true}
	for _, m := range mounts {
		baseOverlay := m.Target == "/overlay" && strings.EqualFold(m.UUID, root.BaseUUID) && (m.Device == "" || strings.EqualFold(m.Device, "/dev/disk/by-uuid/"+root.BaseUUID)) && m.Label == ""
		// A disabled reference to this LV still belongs to its owning module;
		// do not silently remove it or let a later toggle resurrect the root.
		if strings.EqualFold(m.UUID, root.Volume.FSUUID) || strings.EqualFold(m.Device, "/dev/disk/by-uuid/"+root.Volume.FSUUID) || aliases[m.Device] || m.Enabled != "0" && (m.Target == "/overlay" && !baseOverlay || m.Target == "/ext_overlay") {
			return errors.New("SANDBOX_RELEASE_STARTUP_REFERENCE: 仍有系统挂载或启动引用，保留关联")
		}
		// Kernel aliases are not stable enough to prove they refer elsewhere.
		if strings.HasPrefix(m.Device, "/dev/dm-") || m.Label != "" && m.UUID == "" {
			return errors.New("SANDBOX_RELEASE_STARTUP_REFERENCE_UNKNOWN: 先核对未绑定UUID的启动引用")
		}
	}
	return nil
}
