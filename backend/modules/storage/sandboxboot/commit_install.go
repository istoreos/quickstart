package sandboxboot

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

type commitInstallProof struct {
	Plan     commitTreePlan
	BaseTree baseTreeSample
}
type commitInstallHooks struct {
	Check func(context.Context) error
	// writing must be durable before the first rename. base-verified receives
	// actual semantic and physical-tree readback, never just the staged plan.
	Phase func(string, commitInstallProof) error
	Sync  func() error
}

func commitDirectoryNames(dir *os.File) ([]string, error) {
	f, e := commitOpen(dir, "")
	if e != nil {
		return nil, e
	}
	defer f.Close()
	var names []string
	for {
		batch, e := f.Readdirnames(128)
		names = append(names, batch...)
		if len(names) > 65536 {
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
	return names, nil
}
func commitInstallScope(base, stage *os.File) error {
	if base == nil || stage == nil {
		return commitError()
	}
	var a, b unix.Stat_t
	if unix.Fstat(int(base.Fd()), &a) != nil || unix.Fstat(int(stage.Fd()), &b) != nil || a.Dev != b.Dev || a.Uid != uint32(os.Geteuid()) || b.Uid != uint32(os.Geteuid()) || a.Mode&unix.S_IFMT != unix.S_IFDIR || b.Mode&unix.S_IFMT != unix.S_IFDIR || a.Mode&0022 != 0 || b.Mode&0022 != 0 {
		return commitError()
	}
	am, e := resetMountID(int(base.Fd()), "")
	if e != nil {
		return e
	}
	bm, e := resetMountID(int(stage.Fd()), "")
	if e != nil || am != bm {
		return commitError()
	}
	for _, pair := range [][2]*os.File{{base, stage}, {stage, base}} {
		inside, e := commitAncestor(pair[0], pair[1])
		if e != nil || inside {
			return commitError()
		}
	}
	return nil
}

// Install swaps only non-control entries on the pinned same filesystem. Old
// payload remains inside the private envelope; this function does not remove
// backups, clear the original root, publish a generation or attempt rollback.
func installCommitTree(ctx context.Context, base, stage *os.File, plan commitTreePlan, namespace string, hooks commitInstallHooks) (proof commitInstallProof, result error) {
	if hooks.Check == nil || hooks.Phase == nil || hooks.Sync == nil || !digestPattern.MatchString(plan.BaseSHA256) || !digestPattern.MatchString(plan.SourceSHA256) || !digestPattern.MatchString(plan.TargetSHA256) || plan.Objects == 0 || plan.Objects > 65536 || plan.Bytes > 4<<30 {
		return proof, commitError()
	}
	if e := ctx.Err(); e != nil {
		return proof, e
	}
	if e := hooks.Check(ctx); e != nil {
		return proof, e
	}
	if e := commitInstallScope(base, stage); e != nil {
		return proof, e
	}
	original, e := scanCommitTree(ctx, base, namespace, &commitBudget{})
	if e != nil {
		return proof, e
	}
	desired, e := scanCommitTree(ctx, stage, namespace, &commitBudget{})
	if e != nil {
		return proof, e
	}
	if original.digest != plan.BaseSHA256 || desired.digest != plan.TargetSHA256 || uint64(desired.objects) != plan.Objects || desired.bytes != plan.Bytes {
		return proof, errors.New("ROOT_COMMIT_INSTALL_PLAN_CHANGED")
	}
	if e = commitCheckParents(original.root, desired.root); e != nil {
		return proof, e
	}
	var parentNode func(*commitNode, string) *commitNode
	parentNode = func(n *commitNode, relative string) *commitNode {
		if n.relative == relative {
			return n
		}
		for _, child := range n.children {
			if commitProtectedParent(child.relative) {
				if found := parentNode(child, relative); found != nil {
					return found
				}
			}
		}
		return nil
	}
	for _, relative := range []string{"etc", "etc/quickstart"} {
		a, b := parentNode(original.root, relative), parentNode(desired.root, relative)
		if (a == nil) != (b == nil) {
			return proof, errors.New("ROOT_COMMIT_CONTROL_PARENT_CHANGED")
		}
	}

	proof.Plan = plan
	if e = hooks.Check(ctx); e != nil {
		return proof, e
	}
	if e = hooks.Phase("writing", proof); e != nil {
		return proof, e
	}
	attempted := false
	synced := false
	defer func() {
		if attempted && !synced {
			result = errors.Join(result, hooks.Sync())
		}
	}()
	var install func(*os.File, *os.File, string) error
	install = func(target, source *os.File, relative string) error {
		a, e := commitDirectoryNames(target)
		if e != nil {
			return e
		}
		b, e := commitDirectoryNames(source)
		if e != nil {
			return e
		}
		names := map[string]bool{}
		for _, n := range a {
			names[n] = true
		}
		for _, n := range b {
			names[n] = true
		}
		if len(names) > 65536 {
			return errBaseLimit
		}
		ordered := make([]string, 0, len(names))
		for n := range names {
			ordered = append(ordered, n)
		}
		sort.Strings(ordered)
		for _, name := range ordered {
			if e := ctx.Err(); e != nil {
				return e
			}
			if name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
				return commitError()
			}
			rel := path.Join(relative, name)
			if baseExcluded(rel) {
				continue
			}
			if e := hooks.Check(ctx); e != nil {
				return e
			}
			if e := commitInstallScope(base, stage); e != nil {
				return e
			}
			var old, new unix.Stat_t
			oldError := unix.Fstatat(int(target.Fd()), name, &old, unix.AT_SYMLINK_NOFOLLOW)
			newError := unix.Fstatat(int(source.Fd()), name, &new, unix.AT_SYMLINK_NOFOLLOW)
			if oldError != nil && oldError != unix.ENOENT || newError != nil && newError != unix.ENOENT {
				return commitError()
			}
			for _, v := range []struct {
				dir    *os.File
				exists bool
			}{{target, oldError == nil}, {source, newError == nil}} {
				if v.exists {
					pm, e := resetMountID(int(v.dir.Fd()), "")
					if e != nil {
						return e
					}
					cm, e := resetMountID(int(v.dir.Fd()), name)
					if e != nil || pm != cm {
						return commitError()
					}
				}
			}
			if commitProtectedParent(rel) {
				if oldError != nil || newError != nil || old.Mode&unix.S_IFMT != unix.S_IFDIR || new.Mode&unix.S_IFMT != unix.S_IFDIR {
					return errors.New("ROOT_COMMIT_CONTROL_PARENT_CHANGED")
				}
				a, e := commitOpen(target, name)
				if e != nil {
					return e
				}
				b, e := commitOpen(source, name)
				if e != nil {
					a.Close()
					return e
				}
				e = install(a, b, rel)
				a.Close()
				b.Close()
				if e != nil {
					return e
				}
				continue
			}
			attempted = true
			switch {
			case oldError == nil && newError == nil:
				e = unix.Renameat2(int(source.Fd()), name, int(target.Fd()), name, unix.RENAME_EXCHANGE)
			case oldError == unix.ENOENT && newError == nil:
				e = unix.Renameat(int(source.Fd()), name, int(target.Fd()), name)
			case oldError == nil && newError == unix.ENOENT:
				e = unix.Renameat(int(target.Fd()), name, int(source.Fd()), name)
			default:
				return commitError()
			}
			if e != nil {
				return e
			}
		}
		return nil
	}
	if original.digest != desired.digest {
		if e = install(base, stage, ""); e != nil {
			return proof, e
		}
	}
	if e = hooks.Check(ctx); e != nil {
		return proof, e
	}
	if e = hooks.Sync(); e != nil {
		return proof, e
	}
	synced = true
	actual, e := scanCommitTree(ctx, base, namespace, &commitBudget{})
	if e != nil {
		return proof, e
	}
	if actual.digest != plan.TargetSHA256 || uint64(actual.objects) != plan.Objects || actual.bytes != plan.Bytes {
		return proof, errors.New("ROOT_COMMIT_BASE_READBACK_MISMATCH")
	}
	raw, e := digestBaseTree(ctx, base, baseTreeLimits{objects: 65536, bytes: 4 << 30, depth: 64})
	if e != nil {
		return proof, e
	}
	if uint64(raw.objects) != plan.Objects || raw.bytes != plan.Bytes {
		return proof, errors.New("ROOT_COMMIT_BASE_READBACK_SCOPE_CHANGED")
	}
	proof.BaseTree = raw
	if e = hooks.Check(ctx); e != nil {
		return proof, e
	}
	if e = hooks.Phase("base-verified", proof); e != nil {
		return proof, e
	}
	return proof, nil
}
