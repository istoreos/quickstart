package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

var errBaseChanged = errors.New("SANDBOX_BASE_CONTENT_CHANGED: 基础层在核实期间变化，保留原记录，请重新核对")
var errBaseLimit = errors.New("SANDBOX_BASE_CONTENT_LIMIT: 基础层内容超过本次核实边界，不能声明恢复兼容")
var errBaseRead = errors.New("SANDBOX_BASE_CONTENT_UNAVAILABLE: 基础层内容或属性尚未完整核实")

type baseTreeLimits struct {
	objects int
	bytes   uint64
	depth   int
}
type baseTreeSample struct {
	digest  string
	objects int
	bytes   uint64
}
type baseInode struct{ device, inode uint64 }
type baseFileSample struct {
	stat            unix.Stat_t
	anchor, content string
}
type baseNodeSample struct {
	relative string
	stat     unix.Stat_t
}
type baseWalker struct {
	ctx       context.Context
	limits    baseTreeLimits
	device    uint64
	hash      hash.Hash
	objects   int
	bytes     uint64
	files     map[baseInode]baseFileSample
	buffer    []byte
	nodes     []baseNodeSample
	pathBytes uint64
}

// Length-delimited fields avoid pathname/content concatenation ambiguity.
func baseField(h hash.Hash, value string) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	h.Write(size[:])
	h.Write([]byte(value))
}
func baseNumber(h hash.Hash, value uint64) {
	var number [8]byte
	binary.BigEndian.PutUint64(number[:], value)
	h.Write(number[:])
}
func baseStable(a, b unix.Stat_t) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino && a.Mode == b.Mode && a.Uid == b.Uid && a.Gid == b.Gid && a.Size == b.Size && a.Nlink == b.Nlink && a.Mtim == b.Mtim && a.Ctim == b.Ctim
}
func baseExcluded(relative string) bool {
	return relative == "etc/quickstart/storage" || relative == "etc/quickstart/sandbox"
}

// Only the owning native boundary opens /overlay/upper. This private walker
// accepts an already pinned directory so tests need no mount/protection bypass.
func digestBaseTree(ctx context.Context, root *os.File, limits baseTreeLimits) (baseTreeSample, error) {
	if limits.objects < 1 || limits.bytes == 0 || limits.depth < 1 {
		return baseTreeSample{}, errBaseLimit
	}
	var before unix.Stat_t
	if unix.Fstat(int(root.Fd()), &before) != nil || before.Mode&unix.S_IFMT != unix.S_IFDIR {
		return baseTreeSample{}, errBaseRead
	}
	fd, err := unix.Openat(int(root.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return baseTreeSample{}, errBaseRead
	}
	file := os.NewFile(uintptr(fd), "base-upper")
	defer file.Close()
	w := baseWalker{ctx: ctx, limits: limits, device: uint64(before.Dev), hash: sha256.New(), files: map[baseInode]baseFileSample{}, buffer: make([]byte, 64*1024)}
	baseField(w.hash, "quickstart-base-upper-content-v1")
	if err = w.directory(file, "", 0, before); err != nil {
		return baseTreeSample{}, err
	}
	// A file or directory already visited can change while a later leaf is
	// read. Re-check all identities/ctime after the walk, not just each open.
	for _, node := range w.nodes {
		if err = ctx.Err(); err != nil {
			return baseTreeSample{}, err
		}
		actual, readError := baseRelativeStat(int(file.Fd()), node.relative)
		if readError != nil || !baseStable(node.stat, actual) {
			return baseTreeSample{}, errBaseChanged
		}
	}
	return baseTreeSample{digest: hex.EncodeToString(w.hash.Sum(nil)), objects: w.objects, bytes: w.bytes}, nil
}
func (w *baseWalker) metadata(relative string, stat unix.Stat_t) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	w.objects++
	if w.objects > w.limits.objects {
		return errBaseLimit
	}
	if uint64(stat.Dev) != w.device {
		return errBaseRead
	}
	if uint64(len(relative)) > 8<<20-w.pathBytes {
		return errBaseLimit
	}
	w.pathBytes += uint64(len(relative))
	w.nodes = append(w.nodes, baseNodeSample{relative: relative, stat: stat})
	baseField(w.hash, relative)
	baseNumber(w.hash, uint64(stat.Mode))
	baseNumber(w.hash, uint64(stat.Uid))
	baseNumber(w.hash, uint64(stat.Gid))
	return nil
}

func baseRelativeStat(root int, relative string) (unix.Stat_t, error) {
	var result unix.Stat_t
	if relative == "" {
		err := unix.Fstat(root, &result)
		return result, err
	}
	parts := strings.Split(relative, "/")
	current, owned := root, -1
	defer func() {
		if owned >= 0 {
			unix.Close(owned)
		}
	}()
	for _, part := range parts[:len(parts)-1] {
		fd, err := unix.Openat(current, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return result, err
		}
		if owned >= 0 {
			unix.Close(owned)
		}
		current, owned = fd, fd
	}
	err := unix.Fstatat(current, parts[len(parts)-1], &result, unix.AT_SYMLINK_NOFOLLOW)
	return result, err
}
func (w *baseWalker) attributes(fd int) error {
	flags, err := unix.IoctlGetInt(fd, unix.FS_IOC_GETFLAGS)
	if err != nil {
		return errBaseRead
	}
	baseNumber(w.hash, uint64(uint32(flags)))
	return w.xattrs(func(buffer []byte) (int, error) { return unix.Flistxattr(fd, buffer) }, func(name string, buffer []byte) (int, error) { return unix.Fgetxattr(fd, name, buffer) })
}
func (w *baseWalker) attributesAt(parent *os.File, name string) error {
	// The parent is pinned, and L* never follows the final symlink or opens a
	// FIFO/device. Fstatat before/after detects replacement of that entry.
	location := "/proc/self/fd/" + strconv.Itoa(int(parent.Fd())) + "/" + name
	return w.xattrs(func(buffer []byte) (int, error) { return unix.Llistxattr(location, buffer) }, func(name string, buffer []byte) (int, error) { return unix.Lgetxattr(location, name, buffer) })
}
func (w *baseWalker) xattrs(list func([]byte) (int, error), get func(string, []byte) (int, error)) error {
	n, err := list(nil)
	if err != nil || n > 64*1024 {
		return errBaseRead
	}
	raw := make([]byte, n)
	if n > 0 {
		n, err = list(raw)
		if err != nil {
			return errBaseRead
		}
	}
	names := strings.Split(strings.TrimRight(string(raw[:n]), "\x00"), "\x00")
	if n == 0 {
		names = nil
	}
	sort.Strings(names)
	baseNumber(w.hash, uint64(len(names)))
	for _, name := range names {
		if err = w.ctx.Err(); err != nil {
			return err
		}
		size, readError := get(name, nil)
		if readError != nil || size > 64*1024 {
			return errBaseRead
		}
		value := make([]byte, size)
		size, readError = get(name, value)
		if readError != nil {
			return errBaseRead
		}
		baseField(w.hash, name)
		baseField(w.hash, string(value[:size]))
	}
	return nil
}
func (w *baseWalker) directory(file *os.File, relative string, depth int, before unix.Stat_t) error {
	if depth > w.limits.depth {
		return errBaseLimit
	}
	if err := w.metadata(relative, before); err != nil {
		return err
	}
	if err := w.attributes(int(file.Fd())); err != nil {
		return err
	}
	var names []string
	for {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		batch, err := file.Readdirnames(128)
		names = append(names, batch...)
		if len(names)+w.objects > w.limits.objects {
			return errBaseLimit
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return errBaseRead
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if name == "." || name == ".." || strings.Contains(name, "/") {
			return errBaseRead
		}
		rel := path.Join(relative, name)
		if baseExcluded(rel) {
			continue
		}
		var stat unix.Stat_t
		if unix.Fstatat(int(file.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW) != nil {
			return errBaseRead
		}
		switch stat.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			fd, err := unix.Openat(int(file.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if err != nil {
				return errBaseRead
			}
			child := os.NewFile(uintptr(fd), "base-directory")
			var actual unix.Stat_t
			err = unix.Fstat(fd, &actual)
			if err == nil && !baseStable(stat, actual) {
				err = errBaseChanged
			}
			if err == nil {
				err = w.directory(child, rel, depth+1, actual)
			}
			child.Close()
			if err != nil {
				return err
			}
		case unix.S_IFREG:
			if err := w.regular(file, name, rel, stat); err != nil {
				return err
			}
		case unix.S_IFLNK:
			if err := w.metadata(rel, stat); err != nil {
				return err
			}
			if err := w.attributesAt(file, name); err != nil {
				return err
			}
			var target string
			for size := 256; ; size *= 2 {
				if size > 16384 {
					return errBaseLimit
				}
				buffer := make([]byte, size)
				n, err := unix.Readlinkat(int(file.Fd()), name, buffer)
				if err != nil {
					return errBaseRead
				}
				if n < size {
					target = string(buffer[:n])
					break
				}
			}
			baseField(w.hash, target)
		case unix.S_IFCHR, unix.S_IFBLK, unix.S_IFIFO, unix.S_IFSOCK:
			if err := w.metadata(rel, stat); err != nil {
				return err
			}
			if err := w.attributesAt(file, name); err != nil {
				return err
			}
			baseNumber(w.hash, uint64(stat.Rdev)) // Includes OverlayFS whiteout devices; never open them.
		default:
			return errBaseRead
		}
		var after unix.Stat_t
		if unix.Fstatat(int(file.Fd()), name, &after, unix.AT_SYMLINK_NOFOLLOW) != nil || !baseStable(stat, after) {
			return errBaseChanged
		}
	}
	var after unix.Stat_t
	if unix.Fstat(int(file.Fd()), &after) != nil || !baseStable(before, after) {
		return errBaseChanged
	}
	return nil
}
func (w *baseWalker) regular(parent *os.File, name, relative string, expected unix.Stat_t) error {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return errBaseRead
	}
	file := os.NewFile(uintptr(fd), "base-file")
	defer file.Close()
	var before unix.Stat_t
	if unix.Fstat(fd, &before) != nil || !baseStable(expected, before) || before.Mode&unix.S_IFMT != unix.S_IFREG {
		return errBaseChanged
	}
	if err = w.metadata(relative, before); err != nil {
		return err
	}
	if err = w.attributes(fd); err != nil {
		return err
	}
	key := baseInode{uint64(before.Dev), before.Ino}
	content, found := w.files[key]
	if found {
		if !baseStable(content.stat, before) {
			return errBaseChanged
		}
	} else {
		if before.Size < 0 || uint64(before.Size) > w.limits.bytes-w.bytes {
			return errBaseLimit
		}
		h := sha256.New()
		var readBytes int64
		for {
			if err = w.ctx.Err(); err != nil {
				return err
			}
			n, readError := file.Read(w.buffer)
			h.Write(w.buffer[:n])
			readBytes += int64(n)
			if readBytes > before.Size {
				return errBaseChanged
			}
			if readError == io.EOF {
				break
			}
			if readError != nil {
				return errBaseRead
			}
		}
		if readBytes != before.Size {
			return errBaseChanged
		}
		w.bytes += uint64(readBytes)
		content = baseFileSample{stat: before, anchor: relative, content: hex.EncodeToString(h.Sum(nil))}
		w.files[key] = content
	}
	baseField(w.hash, content.anchor)
	baseField(w.hash, content.content)
	var after unix.Stat_t
	if unix.Fstat(fd, &after) != nil || !baseStable(before, after) {
		return errBaseChanged
	}
	return nil
}
