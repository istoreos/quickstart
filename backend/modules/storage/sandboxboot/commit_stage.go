package sandboxboot

import (
	"context"
	"errors"
	"golang.org/x/sys/unix"
	"io"
	"os"
)

type commitCopier struct {
	ctx       context.Context
	stage     *os.File
	namespace string
	links     map[baseInode]string
	check     func(context.Context) error
}

func (c *commitCopier) clone(source, dest *os.File, node *commitNode) error {
	if e := c.ctx.Err(); e != nil {
		return e
	}
	if e := c.check(c.ctx); e != nil {
		return e
	}
	kind := node.stat.Mode & unix.S_IFMT
	var actual unix.Stat_t
	if unix.Fstatat(int(source.Fd()), node.name, &actual, unix.AT_SYMLINK_NOFOLLOW) != nil || !baseStable(actual, node.stat) {
		return commitError()
	}
	switch kind {
	case unix.S_IFDIR:
		if e := unix.Mkdirat(int(dest.Fd()), node.name, 0700); e != nil {
			return e
		}
		a, e := commitOpen(source, node.name)
		if e != nil {
			return e
		}
		defer a.Close()
		b, e := commitOpen(dest, node.name)
		if e != nil {
			return e
		}
		defer b.Close()
		for _, n := range node.children {
			if e := c.clone(a, b, n); e != nil {
				return e
			}
		}
	case unix.S_IFREG:
		key := baseInode{uint64(node.stat.Dev), node.stat.Ino}
		if anchor, ok := c.links[key]; ok {
			if e := unix.Linkat(int(c.stage.Fd()), anchor, int(dest.Fd()), node.name, 0); e != nil {
				return e
			}
		} else {
			fd, e := unix.Openat(int(source.Fd()), node.name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if e != nil {
				return e
			}
			a := os.NewFile(uintptr(fd), "commit-input")
			defer a.Close()
			out, e := unix.Openat(int(dest.Fd()), node.name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
			if e != nil {
				return e
			}
			b := os.NewFile(uintptr(out), "commit-stage-file")
			defer b.Close()
			buffer := make([]byte, 64*1024)
			var copied int64
			for {
				if e := c.ctx.Err(); e != nil {
					return e
				}
				if e := c.check(c.ctx); e != nil {
					return e
				}
				read, e := a.Read(buffer)
				if copied+int64(read) > node.stat.Size {
					return commitError()
				}
				if read > 0 {
					n, e := b.Write(buffer[:read])
					if e != nil {
						return e
					}
					if n != read {
						return io.ErrShortWrite
					}
					copied += int64(n)
				}
				if e == io.EOF {
					break
				}
				if e != nil {
					return e
				}
			}
			if copied != node.stat.Size {
				return commitError()
			}
			c.links[key] = node.relative
		}
	case unix.S_IFLNK:
		if e := unix.Symlinkat(node.target, int(dest.Fd()), node.name); e != nil {
			return e
		}
	case unix.S_IFCHR:
		if e := unix.Mknodat(int(dest.Fd()), node.name, node.stat.Mode, 0); e != nil {
			return e
		}
	default:
		return commitError()
	}
	if e := commitSetAttrs(dest, node.name, node, node.attrs); e != nil {
		return e
	}
	if unix.Fstatat(int(source.Fd()), node.name, &actual, unix.AT_SYMLINK_NOFOLLOW) != nil || !baseStable(actual, node.stat) {
		return commitError()
	}
	return nil
}
func (c *commitCopier) merge(source, dest *os.File, node *commitNode) error {
	if e := c.ctx.Err(); e != nil {
		return e
	}
	if e := c.check(c.ctx); e != nil {
		return e
	}
	for _, child := range node.children {
		var before unix.Stat_t
		e := unix.Fstatat(int(dest.Fd()), child.name, &before, unix.AT_SYMLINK_NOFOLLOW)
		exists := e == nil
		if e != nil && e != unix.ENOENT {
			return e
		}
		if child.stat.Mode&unix.S_IFMT != unix.S_IFDIR {
			if e = commitRemove(dest, child.name); e != nil {
				return e
			}
			if e = c.clone(source, dest, child); e != nil {
				return e
			}
			continue
		}
		replacedType := exists && before.Mode&unix.S_IFMT != unix.S_IFDIR
		if replacedType {
			if e = commitRemove(dest, child.name); e != nil {
				return e
			}
			exists = false
		}
		if !exists {
			if e = unix.Mkdirat(int(dest.Fd()), child.name, 0700); e != nil {
				return e
			}
		}
		a, e := commitOpen(source, child.name)
		if e != nil {
			return e
		}
		b, e := commitOpen(dest, child.name)
		if e != nil {
			a.Close()
			return e
		}
		attrs := map[string][]byte{}
		for k, v := range child.attrs {
			attrs[k] = v
		}
		oldAttrs, e := commitAttrs(int(b.Fd()), "")
		if e == nil && (string(oldAttrs[c.namespace+"opaque"]) == "y" || replacedType) {
			attrs[c.namespace+"opaque"] = []byte("y")
		}
		if e == nil && commitOpaque(child, c.namespace) {
			for {
				names, readError := b.Readdirnames(128)
				for _, name := range names {
					if e = commitRemove(b, name); e != nil {
						break
					}
				}
				if e != nil || readError == io.EOF {
					break
				}
				if readError != nil {
					e = readError
					break
				}
			}
		}
		if e == nil {
			e = c.merge(a, b, child)
		}
		a.Close()
		b.Close()
		if e != nil {
			return e
		}
		if !commitProtectedParent(child.relative) {
			if e = commitSetAttrs(dest, child.name, child, attrs); e != nil {
				return e
			}
		}
	}
	return nil
}
func stageCommitTree(ctx context.Context, base, root, stage *os.File, namespace string, hooks commitStageHooks) (plan commitTreePlan, result error) {
	if base == nil || root == nil || stage == nil || hooks.Check == nil || hooks.Sync == nil {
		return plan, commitError()
	}
	if e := hooks.Check(ctx); e != nil {
		return plan, e
	}
	for _, a := range []*os.File{base, root} {
		for _, b := range []*os.File{stage} {
			for _, pair := range [][2]*os.File{{a, b}, {b, a}} {
				same, e := commitAncestor(pair[0], pair[1])
				if e != nil || same {
					return plan, commitError()
				}
			}
		}
	}
	var st, bs unix.Stat_t
	if unix.Fstat(int(stage.Fd()), &st) != nil || unix.Fstat(int(base.Fd()), &bs) != nil || st.Dev != bs.Dev || st.Uid != uint32(os.Geteuid()) || st.Mode&0022 != 0 {
		return plan, commitError()
	}
	bm, e := resetMountID(int(base.Fd()), "")
	if e != nil {
		return plan, e
	}
	sm, e := resetMountID(int(stage.Fd()), "")
	if e != nil || bm != sm {
		return plan, commitError()
	}
	probe, e := commitOpen(stage, "")
	if e != nil {
		return plan, e
	}
	names, e := probe.Readdirnames(1)
	probe.Close()
	if e != io.EOF || len(names) != 0 {
		return plan, errors.New("ROOT_COMMIT_STAGE_NOT_EMPTY")
	}
	for _, pair := range [][2]*os.File{{base, root}, {root, base}} {
		same, e := commitAncestor(pair[0], pair[1])
		if e != nil || same {
			return plan, commitError()
		}
	}
	budget := &commitBudget{}
	a, e := scanCommitTree(ctx, base, namespace, budget)
	if e != nil {
		return plan, e
	}
	b, e := scanCommitTree(ctx, root, namespace, budget)
	if e != nil {
		return plan, e
	}
	if e = commitCheckParents(a.root, b.root); e != nil {
		return plan, e
	}
	if e = commitHeadroom(stage, budget); e != nil {
		return plan, e
	}
	wrote := true
	defer func() {
		if wrote && result != nil {
			result = errors.Join(result, hooks.Sync())
		}
	}()
	copier := commitCopier{ctx: ctx, stage: stage, namespace: namespace, links: map[baseInode]string{}, check: hooks.Check}
	for _, n := range a.root.children {
		if e = copier.clone(base, stage, n); e != nil {
			return plan, e
		}
	}
	if e = commitSetAttrs(stage, "", a.root, a.root.attrs); e != nil {
		return plan, e
	}
	copier.links = map[baseInode]string{}
	if e = copier.merge(root, stage, b.root); e != nil {
		return plan, e
	}
	if e = commitTreeUnchanged(base, a.root); e != nil {
		return plan, e
	}
	if e = commitTreeUnchanged(root, b.root); e != nil {
		return plan, e
	}
	afterA, e := scanCommitTree(ctx, base, namespace, &commitBudget{})
	if e != nil || afterA.digest != a.digest {
		return plan, commitError()
	}
	afterB, e := scanCommitTree(ctx, root, namespace, &commitBudget{})
	if e != nil || afterB.digest != b.digest {
		return plan, commitError()
	}
	if e = hooks.Check(ctx); e != nil {
		return plan, e
	}
	if e = hooks.Sync(); e != nil {
		return plan, e
	}
	wrote = false
	target, e := scanCommitTree(ctx, stage, namespace, &commitBudget{})
	if e != nil {
		return plan, e
	}
	return commitTreePlan{BaseSHA256: a.digest, SourceSHA256: b.digest, TargetSHA256: target.digest, Objects: uint64(target.objects), Bytes: target.bytes}, nil
}

func commitHeadroom(directory *os.File, budget *commitBudget) error {
	var space unix.Statfs_t
	if unix.Fstatfs(int(directory.Fd()), &space) != nil || space.Bsize <= 0 {
		return commitError()
	}
	reserve := uint64(16<<20) + uint64(budget.objects)*uint64(space.Bsize)
	need := budget.bytes + reserve
	if uint64(space.Bavail) > ^uint64(0)/uint64(space.Bsize) || need < uint64(reserve) || uint64(space.Bavail)*uint64(space.Bsize) < need || uint64(space.Ffree) < uint64(budget.objects)+64 {
		return errors.New("ROOT_COMMIT_BASE_HEADROOM_LOW")
	}
	return nil
}
