package sandboxboot

import (
	"context"
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type commitTreeFixture struct {
	base, root, stage             *os.File
	basePath, rootPath, stagePath string
}

func commitTrees(t *testing.T) commitTreeFixture {
	t.Helper()
	parent := t.TempDir()
	var result commitTreeFixture
	slots := []struct {
		name string
		file **os.File
		path *string
	}{{"base", &result.base, &result.basePath}, {"root", &result.root, &result.rootPath}, {"stage", &result.stage, &result.stagePath}}
	for _, slot := range slots {
		*slot.path = filepath.Join(parent, slot.name)
		if e := os.Mkdir(*slot.path, 0700); e != nil {
			t.Fatal(e)
		}
		f, e := os.Open(*slot.path)
		if e != nil {
			t.Fatal(e)
		}
		*slot.file = f
		t.Cleanup(func() { f.Close() })
	}
	return result
}
func commitFile(t *testing.T, root, name, value string) {
	t.Helper()
	file := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(file, []byte(value), 0640); e != nil {
		t.Fatal(e)
	}
}
func commitRead(t *testing.T, root, name string) string {
	t.Helper()
	v, e := os.ReadFile(filepath.Join(root, name))
	if e != nil {
		t.Fatal(e)
	}
	return string(v)
}
func commitStageTestHooks(f *os.File) commitStageHooks {
	return commitStageHooks{Check: func(ctx context.Context) error { return ctx.Err() }, Sync: func() error { return unix.Syncfs(int(f.Fd())) }}
}
func commitSample(t *testing.T, f *os.File) string {
	t.Helper()
	v, e := scanCommitTree(context.Background(), f, "user.overlay.", &commitBudget{})
	if e != nil {
		t.Fatal(e)
	}
	return v.digest
}
func commitInode(t *testing.T, name string) unix.Stat_t {
	t.Helper()
	var st unix.Stat_t
	if e := unix.Lstat(name, &st); e != nil {
		t.Fatal(e)
	}
	return st
}
func TestCommitStageMergesOnlyNewSiblingAndKeepsControlsLinksAndSources(t *testing.T) {
	f := commitTrees(t)
	for _, v := range []struct{ name, value string }{{"keep", "lower"}, {"replace", "before"}, {"linked-a", "old links"}, {"etc/quickstart/storage/state", "canonical-control"}} {
		commitFile(t, f.basePath, v.name, v.value)
	}
	if e := os.Link(filepath.Join(f.basePath, "linked-a"), filepath.Join(f.basePath, "linked-b")); e != nil {
		t.Fatal(e)
	}
	for _, v := range []struct{ name, value string }{{"replace", "after"}, {"linked-a", "new links"}, {"etc/quickstart/storage/state", "foreign-upper-control"}} {
		commitFile(t, f.rootPath, v.name, v.value)
	}
	if e := os.Link(filepath.Join(f.rootPath, "linked-a"), filepath.Join(f.rootPath, "linked-c")); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(t.TempDir(), "independent")
	if e := os.WriteFile(outside, []byte("peer survives"), 0600); e != nil {
		t.Fatal(e)
	}
	beforePeer := commitInode(t, outside)
	if e := os.Symlink(outside, filepath.Join(f.rootPath, "peer-link")); e != nil {
		t.Fatal(e)
	}
	if e := unix.Setxattr(filepath.Join(f.rootPath, "replace"), "user.note", []byte("root metadata"), 0); e != nil {
		t.Fatal(e)
	}
	beforeBase, beforeRoot := commitSample(t, f.base), commitSample(t, f.root)
	plan, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage))
	if e != nil {
		t.Fatal(e)
	}
	if plan.SourceSHA256 != beforeRoot || plan.TargetSHA256 != commitSample(t, f.stage) || plan.Objects == 0 {
		t.Fatal("stage did not produce complete source/result proof")
	}
	if commitRead(t, f.stagePath, "keep") != "lower" || commitRead(t, f.stagePath, "replace") != "after" || commitRead(t, f.stagePath, "linked-b") != "old links" {
		t.Fatal("incorrect upper/lower merge")
	}
	a, b, c := commitInode(t, filepath.Join(f.stagePath, "linked-a")), commitInode(t, filepath.Join(f.stagePath, "linked-b")), commitInode(t, filepath.Join(f.stagePath, "linked-c"))
	if a.Ino != c.Ino || a.Ino == b.Ino {
		t.Fatal("hardlink override changed retained lower alias")
	}
	original := commitInode(t, filepath.Join(f.rootPath, "linked-a"))
	if original.Ino == a.Ino && original.Dev == a.Dev {
		t.Fatal("staging linked back to original source")
	}
	target, e := os.Readlink(filepath.Join(f.stagePath, "peer-link"))
	if e != nil || target != outside {
		t.Fatal("peer symlink followed or rewritten", e)
	}
	if commitInode(t, outside).Ino != beforePeer.Ino || commitRead(t, filepath.Dir(outside), "independent") != "peer survives" {
		t.Fatal("independent file modified")
	}
	if _, e = os.Lstat(filepath.Join(f.stagePath, "etc/quickstart/storage")); !os.IsNotExist(e) {
		t.Fatal("canonical control copied into stage", e)
	}
	if commitRead(t, f.basePath, "etc/quickstart/storage/state") != "canonical-control" || beforeBase != commitSample(t, f.base) || beforeRoot != commitSample(t, f.root) {
		t.Fatal("source or control changed")
	}
	attrs, e := commitAttrs(int(f.stage.Fd()), "replace")
	if e != nil || string(attrs["user.note"]) != "root metadata" {
		t.Fatal("xattrs lost", e)
	}
	src, dst := commitInode(t, filepath.Join(f.rootPath, "replace")), commitInode(t, filepath.Join(f.stagePath, "replace"))
	if src.Mode != dst.Mode || src.Uid != dst.Uid || src.Gid != dst.Gid || src.Mtim != dst.Mtim {
		t.Fatal("file metadata lost")
	}
}
func TestCommitStagePreservesOpaqueLowerAndUpperAndTypeChangeHiding(t *testing.T) {
	f := commitTrees(t)
	commitFile(t, f.basePath, "lower-opaque/old", "keep")
	commitFile(t, f.rootPath, "lower-opaque/new", "new")
	commitFile(t, f.basePath, "upper-opaque/old", "hide")
	commitFile(t, f.rootPath, "upper-opaque/new", "new")
	commitFile(t, f.basePath, "type-change", "lower file hides ROM directory")
	commitFile(t, f.rootPath, "type-change/new", "new child")
	commitFile(t, f.basePath, "reverse/old", "old dir")
	commitFile(t, f.rootPath, "reverse", "new regular")
	for _, d := range []string{filepath.Join(f.basePath, "lower-opaque"), filepath.Join(f.rootPath, "upper-opaque")} {
		if e := unix.Setxattr(d, "user.overlay.opaque", []byte("y"), 0); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage)); e != nil {
		t.Fatal(e)
	}
	if commitRead(t, f.stagePath, "lower-opaque/old") != "keep" || commitRead(t, f.stagePath, "lower-opaque/new") != "new" || commitRead(t, f.stagePath, "upper-opaque/new") != "new" || commitRead(t, f.stagePath, "reverse") != "new regular" {
		t.Fatal("wrong merged view")
	}
	if _, e := os.Lstat(filepath.Join(f.stagePath, "upper-opaque/old")); !os.IsNotExist(e) {
		t.Fatal("opaque upper leaked hidden base child")
	}
	for _, d := range []string{"lower-opaque", "upper-opaque", "type-change"} {
		attrs, e := commitAttrs(int(f.stage.Fd()), d)
		if e != nil || string(attrs["user.overlay.opaque"]) != "y" {
			t.Fatal("ROM masking semantics lost", d, e)
		}
	}
	if commitRead(t, f.basePath, "upper-opaque/old") != "hide" || commitRead(t, f.basePath, "reverse/old") != "old dir" {
		t.Fatal("stage mutated original lower")
	}
}
func TestCommitStageRejectsUnverifiedInputsBeforeAnyScratchWrite(t *testing.T) {
	for _, mode := range []string{"nonempty", "same", "descendant", "ancestor", "sources-alias", "fifo", "redirect", "wrong-namespace", "protected-symlink", "protected-opaque", "protected-metadata", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			f := commitTrees(t)
			commitFile(t, f.basePath, "original", "base")
			commitFile(t, f.rootPath, "new", "root")
			base, root, stage := f.base, f.root, f.stage
			namespace := "user.overlay."
			ctx := context.Background()
			switch mode {
			case "nonempty":
				commitFile(t, f.stagePath, "occupied", "keep")
			case "same":
				stage = base
			case "descendant":
				os.Mkdir(filepath.Join(f.basePath, "nested"), 0700)
				var e error
				stage, e = os.Open(filepath.Join(f.basePath, "nested"))
				if e != nil {
					t.Fatal(e)
				}
				defer stage.Close()
			case "ancestor":
				os.Mkdir(filepath.Join(f.stagePath, "source"), 0700)
				var e error
				base, e = os.Open(filepath.Join(f.stagePath, "source"))
				if e != nil {
					t.Fatal(e)
				}
				defer base.Close()
			case "sources-alias":
				root = base
			case "fifo":
				if e := unix.Mkfifo(filepath.Join(f.rootPath, "pipe"), 0600); e != nil {
					t.Fatal(e)
				}
			case "redirect":
				os.Mkdir(filepath.Join(f.rootPath, "redirect"), 0700)
				if e := unix.Setxattr(filepath.Join(f.rootPath, "redirect"), "user.overlay.redirect", []byte("/elsewhere"), 0); e != nil {
					t.Fatal(e)
				}
			case "wrong-namespace":
				namespace = "other."
			case "protected-symlink":
				os.Symlink(t.TempDir(), filepath.Join(f.rootPath, "etc"))
			case "protected-opaque":
				os.Mkdir(filepath.Join(f.rootPath, "etc"), 0700)
				unix.Setxattr(filepath.Join(f.rootPath, "etc"), "user.overlay.opaque", []byte("y"), 0)
			case "protected-metadata":
				os.Chmod(f.rootPath, 0755)
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if _, e := stageCommitTree(ctx, base, root, stage, namespace, commitStageTestHooks(stage)); e == nil {
				t.Fatal("unverified input admitted")
			}
			if commitRead(t, f.basePath, "original") != "base" || commitRead(t, f.rootPath, "new") != "root" {
				t.Fatal("qualification touched source")
			}
			if mode != "nonempty" && mode != "ancestor" {
				items, e := os.ReadDir(f.stagePath)
				if e != nil || len(items) != 0 {
					t.Fatal("scratch changed before complete qualification", e)
				}
			}
		})
	}
}
func TestCommitStageStopsOnChangedSourceCancellationAndSyncFailure(t *testing.T) {
	for _, mode := range []string{"source-changed", "cancelled", "sync"} {
		t.Run(mode, func(t *testing.T) {
			f := commitTrees(t)
			commitFile(t, f.basePath, "base", "base")
			commitFile(t, f.rootPath, "root", "root")
			before := commitSample(t, f.base)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hooks := commitStageTestHooks(f.stage)
			count := 0
			hooks.Check = func(context.Context) error {
				count++
				if count == 2 {
					switch mode {
					case "source-changed":
						commitFile(t, f.rootPath, "root", "changed")
					case "cancelled":
						cancel()
					}
				}
				return ctx.Err()
			}
			if mode == "sync" {
				hooks.Sync = func() error { return errors.New("injected stage sync failure") }
			}
			if _, e := stageCommitTree(ctx, f.base, f.root, f.stage, "user.overlay.", hooks); e == nil {
				t.Fatal("unverified stage reported ready", mode)
			}
			if commitSample(t, f.base) != before {
				t.Fatal("stage failure changed base")
			}
		})
	}
}
func TestCommitScannerRejectsControlParentAndOtherOverlayNamespace(t *testing.T) {
	f := commitTrees(t)
	os.Mkdir(filepath.Join(f.rootPath, "data"), 0700)
	if e := unix.Setxattr(filepath.Join(f.rootPath, "data"), "user.overlay.opaque", []byte("y"), 0); e != nil {
		t.Fatal(e)
	}
	if _, e := scanCommitTree(context.Background(), f.root, "trusted.overlay.", &commitBudget{}); e == nil || !strings.Contains(e.Error(), "UNVERIFIED") {
		t.Fatal("inactive namespace interpreted as trusted masking", e)
	}
}

func TestCommitStageCopiesWhiteoutWithoutOpeningItsDeviceWhenSupported(t *testing.T) {
	f := commitTrees(t)
	commitFile(t, f.basePath, "removed", "old lower value")
	if e := unix.Mknod(filepath.Join(f.rootPath, "removed"), unix.S_IFCHR|0600, 0); e != nil {
		if e == unix.EPERM || e == unix.EACCES || e == unix.EOPNOTSUPP {
			t.Skip("whiteout mknod requires privileged native/VM verification")
		}
		t.Fatal(e)
	}
	if _, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage)); e != nil {
		t.Fatal(e)
	}
	st := commitInode(t, filepath.Join(f.stagePath, "removed"))
	if st.Mode&unix.S_IFMT != unix.S_IFCHR || st.Rdev != 0 || st.Mode&0777 != 0600 {
		t.Fatal("whiteout representation changed")
	}
	if commitRead(t, f.basePath, "removed") != "old lower value" {
		t.Fatal("staging deleted original base")
	}
}

func TestCommitUnsupportedRetainedNodeRejectsBeforeOpeningOrStaging(t *testing.T) {
	f := commitTrees(t)
	name := "opt/docker/volumes/backingFsBlockDev"
	full := filepath.Join(f.basePath, name)
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(full, 0600); err != nil {
		t.Fatal(err)
	}
	before := commitInode(t, full)
	_, err := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage))
	var unsupported *CommitUnsupportedNode
	if !errors.As(err, &unsupported) || unsupported.Relative != name || !strings.HasPrefix(err.Error(), "ROOT_COMMIT_SPECIAL_FILE_UNSUPPORTED:") {
		t.Fatal("special node not attributed safely", err)
	}
	if strings.Contains(err.Error(), name) {
		t.Fatal("internal source path leaked into public error")
	}
	if after := commitInode(t, full); !baseStable(before, after) {
		t.Fatal("rejected source changed")
	}
	names, e := os.ReadDir(f.stagePath)
	if e != nil || len(names) != 0 {
		t.Fatal("rejection wrote stage", e)
	}
	if e := os.Remove(full); e != nil {
		t.Fatal(e)
	}
	commitFile(t, f.basePath, name, "ordinary file with same name")
	if _, e := scanCommitTree(context.Background(), f.base, "user.overlay.", &commitBudget{}); e != nil {
		t.Fatal("directory/file name alone blocked commit", e)
	}
}
