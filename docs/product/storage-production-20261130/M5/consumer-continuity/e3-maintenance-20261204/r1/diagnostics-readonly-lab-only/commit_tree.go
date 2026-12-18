package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"hash"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

// Private staging only. Callers pin/qualify the source layers and a NEW empty
// sibling directory inside an owner-qualified private 0700 envelope on the
// base filesystem. Copied data permissions never make that envelope public.
// This function cannot install a
// base, clear a root, invoke commands, or open a caller-supplied pathname.
// Linux UAPI include/uapi/linux/fs.h: SYNC, NODUMP, NOATIME, DIRSYNC.
const commitSemanticFlags = 0x00000008 | 0x00000040 | 0x00000080 | 0x00010000
const commitGeneratedFlags = 0x00080000 | 0x00001000 | 0x10000000 // extents/index/inline storage representation

type commitNode struct {
	name, relative, target string
	stat                   unix.Stat_t
	flags                  int
	attrs                  map[string][]byte
	children               []*commitNode
}
type commitTree struct {
	root    *commitNode
	digest  string
	objects int
	bytes   uint64
}
type commitBudget struct {
	objects                  int
	bytes, attributes, paths uint64
}
type commitScanner struct {
	ctx       context.Context
	mount     uint64
	namespace string
	budget    *commitBudget
	files     map[baseInode]baseFileSample
	nodes     []*commitNode
	hash      hash.Hash
	bytes     uint64
}
type commitTreePlan struct {
	BaseSHA256, SourceSHA256, TargetSHA256 string
	Objects                                uint64
	Bytes                                  uint64
}
type commitStageHooks struct {
	Check func(context.Context) error
	Sync  func() error
}

func commitProtectedParent(relative string) bool {
	return relative == "" || relative == "etc" || relative == "etc/quickstart"
}
func commitError() error {
	return errors.New("ROOT_COMMIT_TREE_UNVERIFIED: 回写内容、属性或边界未完整核实，保留现状")
}
func commitAttrs(parent int, name string) (map[string][]byte, error) {
	location := fmt.Sprintf("/proc/self/fd/%d/%s", parent, name)
	list := func(b []byte) (int, error) {
		if name == "" {
			return unix.Flistxattr(parent, b)
		}
		return unix.Llistxattr(location, b)
	}
	get := func(key string, b []byte) (int, error) {
		if name == "" {
			return unix.Fgetxattr(parent, key, b)
		}
		return unix.Lgetxattr(location, key, b)
	}
	n, e := list(nil)
	if e != nil || n > 65536 {
		return nil, commitError()
	}
	raw := make([]byte, n)
	if n > 0 {
		if n, e = list(raw); e != nil {
			return nil, commitError()
		}
	}
	attrs := map[string][]byte{}
	total := 0
	if n == 0 {
		return attrs, nil
	}
	for _, key := range strings.Split(strings.TrimRight(string(raw[:n]), "\x00"), "\x00") {
		size, e := get(key, nil)
		if e != nil || size > 65536 {
			return nil, commitError()
		}
		v := make([]byte, size)
		n, e := get(key, v)
		if e != nil || n != size {
			return nil, commitError()
		}
		total += len(key) + len(v)
		if total > 65536 {
			return nil, commitError()
		}
		attrs[key] = v
	}
	return attrs, nil
}
func commitOpaque(n *commitNode, namespace string) bool {
	return string(n.attrs[namespace+"opaque"]) == "y"
}
func (s *commitScanner) scan(parent *os.File, name, relative string, depth int) (*commitNode, error) {
	if e := s.ctx.Err(); e != nil {
		return nil, e
	}
	if depth > 64 {
		return nil, errBaseLimit
	}
	s.budget.objects++
	s.budget.paths += uint64(len(relative))
	if s.budget.objects > 65536 || s.budget.paths > 8<<20 {
		return nil, errBaseLimit
	}
	n := &commitNode{name: name, relative: relative}
	if name == "" {
		if unix.Fstat(int(parent.Fd()), &n.stat) != nil {
			return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=135 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
		}
	} else {
		if name == "." || name == ".." || strings.ContainsAny(name, "/\x00") || unix.Fstatat(int(parent.Fd()), name, &n.stat, unix.AT_SYMLINK_NOFOLLOW) != nil {
			return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=139 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
		}
	}
	mount, e := resetMountID(int(parent.Fd()), name)
	if e != nil || mount != s.mount {
		return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=144 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
	}
	kind := n.stat.Mode & unix.S_IFMT
	if kind != unix.S_IFDIR && kind != unix.S_IFREG && kind != unix.S_IFLNK && (kind != unix.S_IFCHR || n.stat.Rdev != 0) {
		return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=148 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
	}
	if commitProtectedParent(relative) && kind != unix.S_IFDIR {
		return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=151 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
	}
	n.attrs, e = commitAttrs(int(parent.Fd()), name)
	if e != nil {
		return nil, e
	}
	keys := make([]string, 0, len(n.attrs))
	for key, v := range n.attrs {
		s.budget.attributes += uint64(len(key) + len(v))
		if s.budget.attributes > 8<<20 {
			return nil, errBaseLimit
		}
		if strings.HasPrefix(key, "trusted.overlay.") || strings.HasPrefix(key, "user.overlay.") {
			if !strings.HasPrefix(key, s.namespace) {
				return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=165 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
			}
			if key == s.namespace+"uuid" && relative != "" {
				return nil, errors.New("ROOT_COMMIT_NESTED_OVERLAY_UNSUPPORTED: 基础或沙箱中含内嵌应用存储层，回写边界尚未完整核实；保留原卷、恢复点和应用数据，当前不执行回写")
			}
			identity, valid := commitOverlayAttribute(n, key, v, s.namespace)
			if !valid {
				return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=172 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
			}
			if identity {
				delete(n.attrs, key)
				continue
			}
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if commitProtectedParent(relative) && commitOpaque(n, s.namespace) {
		return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=183 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
	}
	s.nodes = append(s.nodes, n)
	baseField(s.hash, relative)
	baseNumber(s.hash, uint64(n.stat.Mode))
	baseNumber(s.hash, uint64(n.stat.Uid))
	baseNumber(s.hash, uint64(n.stat.Gid))
	if kind != unix.S_IFDIR {
		baseNumber(s.hash, uint64(n.stat.Mtim.Sec))
		baseNumber(s.hash, uint64(n.stat.Mtim.Nsec))
	}
	baseNumber(s.hash, uint64(len(keys)))
	for _, key := range keys {
		baseField(s.hash, key)
		baseField(s.hash, string(n.attrs[key]))
	}
	var f *os.File
	if kind == unix.S_IFREG || kind == unix.S_IFDIR {
		fd, e := unix.Openat(int(parent.Fd()), nameOrDot(name), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if e != nil {
			return nil, e
		}
		f = os.NewFile(uintptr(fd), "commit-source")
		defer f.Close()
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || !baseStable(st, n.stat) {
			return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=209 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
		}
		n.flags, e = unix.IoctlGetInt(fd, unix.FS_IOC_GETFLAGS)
		if e != nil || n.flags & ^(commitSemanticFlags|commitGeneratedFlags) != 0 {
			return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=213 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
		}
		baseNumber(s.hash, uint64(n.flags&commitSemanticFlags))
	}
	switch kind {
	case unix.S_IFDIR:
		var names []string
		for {
			batch, e := f.Readdirnames(128)
			names = append(names, batch...)
			if len(names)+s.budget.objects > 65536 {
				return nil, errBaseLimit
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
		}
		sort.Strings(names)
		for _, child := range names {
			rel := path.Join(relative, child)
			if baseExcluded(rel) {
				continue
			}
			v, e := s.scan(f, child, rel, depth+1)
			if e != nil {
				return nil, e
			}
			n.children = append(n.children, v)
		}
	case unix.S_IFREG:
		key := baseInode{uint64(n.stat.Dev), n.stat.Ino}
		entry, found := s.files[key]
		if found {
			if !baseStable(entry.stat, n.stat) {
				return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=250 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
			}
		} else {
			s.budget.bytes += uint64(n.stat.Size)
			s.bytes += uint64(n.stat.Size)
			if n.stat.Size < 0 || s.budget.bytes > 4<<30 {
				return nil, errBaseLimit
			}
			h := sha256.New()
			buf := make([]byte, 64*1024)
			var size int64
			for {
				if e := s.ctx.Err(); e != nil {
					return nil, e
				}
				read, e := f.Read(buf)
				h.Write(buf[:read])
				size += int64(read)
				if size > n.stat.Size {
					return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=269 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
				}
				if e == io.EOF {
					break
				}
				if e != nil {
					return nil, e
				}
			}
			if size != n.stat.Size {
				return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=279 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
			}
			entry = baseFileSample{stat: n.stat, anchor: relative, content: hex.EncodeToString(h.Sum(nil))}
			s.files[key] = entry
		}
		baseField(s.hash, entry.anchor)
		baseField(s.hash, entry.content)

	case unix.S_IFLNK:
		buf := make([]byte, 16385)
		size, e := unix.Readlinkat(int(parent.Fd()), name, buf)
		if e != nil || size >= len(buf) {
			return nil, fmt.Errorf("[E3-COMMIT-DIAG] line=291 path=%q flags=%x mode=%o attrs=%d: %w", relative, n.flags, n.stat.Mode, len(n.attrs), commitError())
		}
		n.target = string(buf[:size])
		baseField(s.hash, n.target)
	case unix.S_IFCHR:
		baseNumber(s.hash, uint64(n.stat.Rdev))
	}
	return n, nil
}
func nameOrDot(name string) string {
	if name == "" {
		return "."
	}
	return name
}
func scanCommitTree(ctx context.Context, root *os.File, namespace string, budget *commitBudget) (commitTree, error) {
	var empty commitTree
	if root == nil {
		return empty, commitError()
	}
	if namespace != "trusted.overlay." && namespace != "user.overlay." {
		return empty, commitError()
	}
	mount, e := resetMountID(int(root.Fd()), "")
	if e != nil {
		return empty, e
	}
	s := commitScanner{ctx: ctx, mount: mount, namespace: namespace, budget: budget, files: map[baseInode]baseFileSample{}, hash: sha256.New()}
	baseField(s.hash, "quickstart-commit-upper-view-v1")
	n, e := s.scan(root, "", "", 0)
	if e != nil {
		return empty, e
	}
	for _, node := range s.nodes {
		st, e := baseRelativeStat(int(root.Fd()), node.relative)
		if e != nil || !baseStable(st, node.stat) {
			return empty, commitError()
		}
	}
	return commitTree{root: n, digest: hex.EncodeToString(s.hash.Sum(nil)), objects: len(s.nodes), bytes: s.bytes}, nil
}

func commitTreeUnchanged(root *os.File, n *commitNode) error {
	st, e := baseRelativeStat(int(root.Fd()), n.relative)
	if e != nil || !baseStable(st, n.stat) {
		return commitError()
	}
	for _, child := range n.children {
		if e := commitTreeUnchanged(root, child); e != nil {
			return e
		}
	}
	return nil
}
