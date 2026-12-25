package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// This private primitive receives only already pinned, owner-qualified upper
// and work FDs. It opens no caller path, follows no symlink and never removes
// either top directory. Only the immutable pre-root owner may supply the hooks.
type rootResetProgress struct {
	Objects        uint64 `json:"objects"`
	RemovedObjects uint64 `json:"removedObjects"`
	ManifestSHA256 string `json:"manifestSHA256"`
}

type rootResetHooks struct {
	Admit func(context.Context) error
	// writing must persist externally before the first unlink. Failure after
	// that boundary must keep the original root blocked, including sync errors.
	Phase func(string, rootResetProgress) error
	Sync  func() error
}

type resetNode struct {
	name     string
	stat     unix.Stat_t
	children []resetNode
}

func resetMountID(fd int, name string) (uint64, error) {
	var stat unix.Statx_t
	if err := unix.Statx(fd, name, unix.AT_EMPTY_PATH|unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &stat); err != nil {
		return 0, err
	}
	if stat.Mask&unix.STATX_MNT_ID != 0 && stat.Mnt_id != 0 {
		return stat.Mnt_id, nil
	}
	// Some development kernels omit STATX_MNT_ID. The kernel's fdinfo is an
	// equivalent mount-instance identity, never a device-number approximation.
	// O_PATH pins the named object itself, including a symlink or a whiteout.
	if name != "" {
		child, err := unix.Openat(fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return 0, err
		}
		defer unix.Close(child)
		fd = child
	}
	var before, after unix.Stat_t
	if err := unix.Fstat(fd, &before); err != nil {
		return 0, err
	}
	file, err := os.Open(fmt.Sprintf("/proc/self/fdinfo/%d", fd))
	if err != nil {
		return 0, err
	}
	defer file.Close()
	var filesystem unix.Statfs_t
	if unix.Fstatfs(int(file.Fd()), &filesystem) != nil || filesystem.Type != unix.PROC_SUPER_MAGIC {
		return 0, errors.New("ROOT_RESET_KERNEL_FDINFO_REQUIRED")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return 0, err
	}
	if len(raw) > 4096 || unix.Fstat(fd, &after) != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Mode != after.Mode {
		return 0, errors.New("ROOT_RESET_DESCRIPTOR_CHANGED")
	}
	var id uint64
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "mnt_id:") {
			continue
		}
		if id != 0 {
			return 0, errors.New("ROOT_RESET_MOUNT_ID_UNKNOWN")
		}
		id, err = strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "mnt_id:")), 10, 64)
		if err != nil || id == 0 {
			return 0, errors.New("ROOT_RESET_MOUNT_ID_UNKNOWN")
		}
	}
	if id == 0 {
		return 0, errors.New("ROOT_RESET_MOUNT_ID_UNKNOWN")
	}
	return id, nil
}

func resetChild(parent int, node resetNode) (*os.File, error) {
	fd, err := unix.Openat(parent, node.name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "reset-directory")
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Dev != node.stat.Dev || stat.Ino != node.stat.Ino || stat.Mode != node.stat.Mode {
		f.Close()
		return nil, errors.New("ROOT_RESET_DIRECTORY_CHANGED")
	}
	return f, nil
}

func clearRootUpperWork(ctx context.Context, upper, work *os.File, hooks rootResetHooks) (progress rootResetProgress, result error) {
	if upper == nil || work == nil || hooks.Admit == nil || hooks.Phase == nil || hooks.Sync == nil {
		return progress, errors.New("ROOT_RESET_OWNER_CONTEXT_REQUIRED")
	}
	var roots [2]unix.Stat_t
	for i, f := range []*os.File{upper, work} {
		if unix.Fstat(int(f.Fd()), &roots[i]) != nil || roots[i].Mode&unix.S_IFMT != unix.S_IFDIR {
			return progress, errors.New("ROOT_RESET_DIRECTORY_REQUIRED")
		}
	}
	mount, err := resetMountID(int(upper.Fd()), "")
	if err != nil {
		return progress, err
	}
	other, err := resetMountID(int(work.Fd()), "")
	if err != nil {
		return progress, err
	}
	if mount != other || roots[0].Dev != roots[1].Dev || roots[0].Ino == roots[1].Ino {
		return progress, errors.New("ROOT_RESET_SCOPE_CHANGED")
	}
	if err = hooks.Admit(ctx); err != nil {
		return progress, err
	}
	hash := sha256.New()
	var scan func(*os.File, int) ([]resetNode, error)
	scan = func(dir *os.File, depth int) ([]resetNode, error) {
		if depth > 64 {
			return nil, errors.New("ROOT_RESET_DEPTH_LIMIT")
		}
		// Open a new directory description, independent of any caller's offset.
		fd, e := unix.Openat(int(dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return nil, e
		}
		read := os.NewFile(uintptr(fd), "reset-scan")
		defer read.Close()
		nodes := []resetNode{}
		for {
			names, e := read.Readdirnames(256)
			if e != nil && e != io.EOF {
				return nil, e
			}
			for _, name := range names {
				if e = ctx.Err(); e != nil {
					return nil, e
				}
				if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
					return nil, errors.New("ROOT_RESET_ENTRY_INVALID")
				}
				progress.Objects++
				if progress.Objects > 65536 {
					return nil, errors.New("ROOT_RESET_OBJECT_LIMIT")
				}
				if progress.Objects%256 == 0 {
					if e = hooks.Admit(ctx); e != nil {
						return nil, e
					}
				}
				node := resetNode{name: name}
				if e = unix.Fstatat(fd, name, &node.stat, unix.AT_SYMLINK_NOFOLLOW); e != nil {
					return nil, e
				}
				id, e := resetMountID(fd, name)
				if e != nil {
					return nil, e
				}
				if id != mount || node.stat.Dev != roots[0].Dev {
					return nil, errors.New("ROOT_RESET_NESTED_MOUNT")
				}
				// Include depth so the audit commitment distinguishes a child from
				// a sibling with the same inode/name sequence after a rename.
				binary.Write(hash, binary.LittleEndian, uint64(depth))
				binary.Write(hash, binary.LittleEndian, uint64(len(name)))
				hash.Write([]byte(name))
				for _, value := range []uint64{node.stat.Ino, uint64(node.stat.Mode), uint64(node.stat.Size)} {
					binary.Write(hash, binary.LittleEndian, value)
				}
				if node.stat.Mode&unix.S_IFMT == unix.S_IFDIR {
					child, e := resetChild(fd, node)
					if e != nil {
						return nil, e
					}
					node.children, e = scan(child, depth+1)
					child.Close()
					if e != nil {
						return nil, e
					}
				}
				nodes = append(nodes, node)
			}
			if e == io.EOF {
				break
			}
		}
		return nodes, nil
	}
	var trees [2][]resetNode
	for i, f := range []*os.File{upper, work} {
		hash.Write([]byte{byte(i)})
		if trees[i], err = scan(f, 0); err != nil {
			return progress, err
		}
	}
	progress.ManifestSHA256 = hex.EncodeToString(hash.Sum(nil))
	if err = hooks.Admit(ctx); err != nil {
		return progress, err
	}
	if err = ctx.Err(); err != nil {
		return progress, err
	}
	if err = hooks.Phase("writing", progress); err != nil {
		return progress, err
	}
	attempted, synced := false, false
	defer func() {
		if attempted && !synced {
			result = errors.Join(result, hooks.Sync())
		}
	}()
	var remove func(*os.File, []resetNode) error
	remove = func(parent *os.File, nodes []resetNode) error {
		for _, node := range nodes {
			if e := ctx.Err(); e != nil {
				return e
			}
			if progress.RemovedObjects%256 == 0 {
				if e := hooks.Admit(ctx); e != nil {
					return e
				}
			}
			var actual unix.Stat_t
			if e := unix.Fstatat(int(parent.Fd()), node.name, &actual, unix.AT_SYMLINK_NOFOLLOW); e != nil {
				return e
			}
			if actual.Dev != node.stat.Dev || actual.Ino != node.stat.Ino || actual.Mode != node.stat.Mode || actual.Mode&unix.S_IFMT != unix.S_IFDIR && actual.Size != node.stat.Size {
				return errors.New("ROOT_RESET_ENTRY_CHANGED")
			}
			id, e := resetMountID(int(parent.Fd()), node.name)
			if e != nil {
				return e
			}
			if id != mount {
				return errors.New("ROOT_RESET_NESTED_MOUNT")
			}
			flags := 0
			if actual.Mode&unix.S_IFMT == unix.S_IFDIR {
				child, e := resetChild(int(parent.Fd()), node)
				if e != nil {
					return e
				}
				e = remove(child, node.children)
				child.Close()
				if e != nil {
					return e
				}
				flags = unix.AT_REMOVEDIR
			}
			attempted = true
			if e = unix.Unlinkat(int(parent.Fd()), node.name, flags); e != nil {
				return e
			}
			progress.RemovedObjects++
		}
		return nil
	}
	for i, f := range []*os.File{upper, work} {
		if err = remove(f, trees[i]); err != nil {
			return progress, err
		}
	}
	if err = hooks.Sync(); err != nil {
		return progress, err
	}
	synced = true
	if err = hooks.Admit(ctx); err != nil {
		return progress, err
	}
	for _, f := range []*os.File{upper, work} {
		nodes, e := scan(f, 0)
		if e != nil {
			return progress, e
		}
		if len(nodes) != 0 {
			return progress, errors.New("ROOT_RESET_NOT_EMPTY")
		}
	}
	if progress.RemovedObjects != progress.Objects {
		return progress, errors.New("ROOT_RESET_READBACK_CHANGED")
	}
	return progress, hooks.Phase("prepared", progress)
}
