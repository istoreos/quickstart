package sandboxboot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

func runtimeDirectoryOpacity(fd int) (bool, error) {
	opaque := false
	for _, namespace := range []string{"trusted.overlay.", "user.overlay."} {
		for _, name := range []string{"opaque", "redirect", "metacopy", "whiteout"} {
			buf := make([]byte, 256)
			size, err := unix.Fgetxattr(fd, namespace+name, buf)
			if err == unix.ENODATA {
				continue
			}
			if err == nil && name == "opaque" && size == 1 && buf[0] == 'y' {
				opaque = true
				continue
			}
			if err != nil || size != 0 {
				return false, errors.New("ROOT_RESET_BASE_RUNTIME_OVERLAY_UNKNOWN")
			}
		}
	}
	return opaque, nil
}

func transparentRuntimeDirectory(fd int) error {
	opaque, err := runtimeDirectoryOpacity(fd)
	if err != nil {
		return err
	}
	if opaque {
		return errors.New("ROOT_RESET_BASE_RUNTIME_OVERLAY_UNKNOWN")
	}
	return nil
}

func runtimeNodeMount(fd int, expected uint64) error {
	actual, err := resetMountID(fd, "")
	if err != nil {
		return err
	}
	if actual != expected {
		return errors.New("ROOT_RESET_BASE_RUNTIME_MOUNT_CHANGED")
	}
	return nil
}

func immutableRuntimeMount(fd int) error {
	var filesystem unix.Statfs_t
	if unix.Fstatfs(fd, &filesystem) != nil || filesystem.Type != unix.SQUASHFS_MAGIC || filesystem.Flags&unix.ST_RDONLY == 0 {
		return errors.New("ROOT_RESET_BASE_RUNTIME_NOT_IMMUTABLE")
	}
	return nil
}

// Resolve only fixed runtime nodes in the existing base-upper/ROM view. A
// symlink, whiteout, opaque/redirect/metacopy parent, or untrusted directory
// prevents fallback. It never mounts a view or writes/copies a file.
func baseRuntimeNode(upper, rom *os.File, relative string) (*os.File, bool, error) {
	return baseLayerNode(relative, []baseViewLayer{{upper, true}, {rom, false}})
}

// Fixed-path module callers share the actual overlay resolver. Every mutable
// layer can hide lower entries; the final immutable layer is audited by caller.
type baseViewLayer struct {
	root    *os.File
	mutable bool
}

func baseLayerNode(relative string, layers []baseViewLayer) (*os.File, bool, error) {
	if relative == "" || relative == "." || relative == ".." || filepath.IsAbs(relative) || filepath.Clean(relative) != relative || strings.HasPrefix(relative, "../") || strings.ContainsAny(relative, "\x00\r\n") {
		return nil, false, errors.New("ROOT_RESET_BASE_RUNTIME_PATH_INVALID")
	}
	for _, layer := range layers {
		root := layer.root
		mount, err := resetMountID(int(root.Fd()), "")
		if err != nil {
			return nil, false, err
		}
		fd, err := unix.Openat(int(root.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, false, err
		}
		parts := strings.Split(relative, "/")
		missing, fallback := false, true
		for i, part := range parts {
			var directory unix.Stat_t
			// The public caller proves ROM is read-only squashfs. Its archived
			// mode bits cannot make it writable; mutable upper parents still
			// require strict permissions. Every child stays on the pinned layer
			// mount, so a mutable bind mount cannot inherit the ROM exemption.
			if unix.Fstat(fd, &directory) != nil || directory.Uid != uint32(os.Geteuid()) || layer.mutable && directory.Mode&0022 != 0 {
				unix.Close(fd)
				return nil, false, errors.New("ROOT_RESET_BASE_RUNTIME_DIRECTORY_UNTRUSTED")
			}
			if layer.mutable {
				opaque, e := runtimeDirectoryOpacity(fd)
				if e != nil {
					unix.Close(fd)
					return nil, false, e
				}
				fallback = fallback && !opaque
			}
			flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
			if i == len(parts)-1 {
				flags = unix.O_PATH | unix.O_NOFOLLOW | unix.O_CLOEXEC
			}
			child, e := unix.Openat(fd, part, flags, 0)
			unix.Close(fd)
			if e == unix.ENOENT {
				if !fallback {
					return nil, false, errors.New("ROOT_RESET_BASE_RUNTIME_OPAQUE_ENTRY_MISSING")
				}
				missing = true
				break
			}
			if e != nil {
				return nil, false, e
			}
			if e = runtimeNodeMount(child, mount); e != nil {
				unix.Close(child)
				return nil, false, e
			}
			fd = child
			if i == len(parts)-1 {
				return os.NewFile(uintptr(fd), "base-runtime-node"), layer.mutable, nil
			}
		}
		if !missing {
			return nil, false, errors.New("ROOT_RESET_BASE_RUNTIME_NODE_UNKNOWN")
		}
	}
	return nil, false, errors.New("ROOT_RESET_BASE_RUNTIME_MISSING")
}

func compareBaseRuntime(ctx context.Context, expected RuntimeIdentity, upper, rom *os.File, startupNames []string) error {
	return compareRuntimeLayers(ctx, expected, []baseViewLayer{{upper, true}, {rom, false}}, startupNames)
}

func compareRuntimeLayers(ctx context.Context, expected RuntimeIdentity, layers []baseViewLayer, startupNames []string) error {
	if !expected.Valid() {
		return errors.New("ROOT_RESET_BASE_RUNTIME_UNVERIFIED")
	}
	items := []struct {
		path, digest string
		executable   bool
	}{
		{"usr/sbin/quickstart", expected.BackendSHA256, true}, {"etc/init.d/quickstart", expected.ServiceSHA256, true}, {"www/luci-static/quickstart/index.js", expected.WebSHA256, false},
	}
	if expected.Protocol == RuntimeProtocol {
		items = append(items, struct {
			path, digest string
			executable   bool
		}{"usr/libexec/quickstart-storage-guard", expected.GuardSHA256, true})
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		node, fromUpper, err := baseLayerNode(item.path, layers)
		if err != nil {
			return err
		}
		hash, err := hashRuntimeDescriptor(node, item.executable, fromUpper)
		node.Close()
		if err != nil {
			return err
		}
		if hash != item.digest {
			return errors.New("ROOT_RESET_BASE_RUNTIME_CHANGED: 基础系统中的管理组件与当前运行版本不一致，暂不能重置")
		}
	}
	for _, name := range startupNames {
		if !rootStartupName.MatchString(name) {
			continue
		}
		node, _, err := baseLayerNode("etc/rc.d/"+name, layers)
		if err != nil {
			continue
		}
		var stat unix.Stat_t
		buf := make([]byte, 256)
		n, e := unix.Readlinkat(int(node.Fd()), "", buf)
		trusted := unix.Fstat(int(node.Fd()), &stat) == nil && stat.Uid == uint32(os.Geteuid()) && stat.Mode&unix.S_IFMT == unix.S_IFLNK
		node.Close()
		if e == nil && trusted && string(buf[:n]) == "../init.d/quickstart" {
			return nil
		}
	}
	return errors.New("ROOT_RESET_BASE_RUNTIME_STARTUP_DISABLED")
}

// CheckBaseRuntime uses fixed paths and a verified immutable root. The owner
// holds its host lease; GET availability does not sample this content. Passing
// early cannot turn a mutable running root into an immutable pre-root caller.
func CheckBaseRuntime(ctx context.Context, root ownership.SandboxRoot, expected RuntimeIdentity, early bool) error {
	if !lease.Held(ctx) {
		return errors.New("ROOT_RESET_BASE_RUNTIME_LEASE_REQUIRED")
	}
	firmware, err := Audit(early)
	if err != nil {
		return err
	}
	if firmware.ID() != root.FirmwareID {
		return errors.New("ROOT_RESET_BASE_RUNTIME_FIRMWARE_CHANGED")
	}
	upper, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return err
	}
	defer upper.Close()
	romPath := "/rom"
	if early {
		romPath = "/"
	}
	fd, err := unix.Open(romPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	rom := os.NewFile(uintptr(fd), "immutable-runtime-root")
	defer rom.Close()
	if err = immutableRuntimeMount(fd); err != nil {
		return err
	}
	// Enumerate both base layers, then qualify every candidate through the
	// actual merged-node resolver. The running root may have different links.
	names, err := baseRuntimeStartupNames(upper, rom)
	if err != nil {
		return err
	}
	return compareBaseRuntime(ctx, expected, upper, rom, names)
}

func baseRuntimeStartupNames(upper, rom *os.File) ([]string, error) {
	return runtimeStartupNames(upper, rom)
}

func runtimeStartupNames(layers ...*os.File) ([]string, error) {
	seen := map[string]bool{}
	names := []string{}
	for _, root := range layers {
		dir, err := appmount.OpenAt(root, "etc/rc.d", false)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		entries, err := dir.ReadDir(-1)
		dir.Close()
		if err != nil {
			return nil, err
		}
		if len(entries) > 1024 {
			return nil, errors.New("ROOT_RESET_BASE_RUNTIME_STARTUP_UNKNOWN")
		}
		for _, entry := range entries {
			if rootStartupName.MatchString(entry.Name()) && !seen[entry.Name()] {
				seen[entry.Name()] = true
				names = append(names, entry.Name())
			}
		}
	}
	return names, nil
}
