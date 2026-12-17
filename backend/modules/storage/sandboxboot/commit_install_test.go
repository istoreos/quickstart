package sandboxboot

import (
	"context"
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"testing"
)

func commitInstallFixture(t *testing.T) (commitTreeFixture, commitTreePlan) {
	t.Helper()
	f := commitTrees(t)
	for _, p := range []string{f.basePath, f.rootPath} {
		commitFile(t, p, "etc/quickstart/storage/state", "canonical")
	}
	commitFile(t, f.basePath, "a", "old-a")
	commitFile(t, f.basePath, "b", "old-b")
	commitFile(t, f.rootPath, "a", "new-a")
	commitFile(t, f.rootPath, "b", "new-b")
	commitFile(t, f.basePath, "etc/config/test", "old-config")
	commitFile(t, f.rootPath, "etc/config/test", "new-config")
	plan, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage))
	if e != nil {
		t.Fatal(e)
	}
	return f, plan
}
func commitInstallTestHooks(f *os.File) commitInstallHooks {
	return commitInstallHooks{Check: func(ctx context.Context) error { return ctx.Err() }, Sync: func() error { return unix.Syncfs(int(f.Fd())) }, Phase: func(string, commitInstallProof) error { return nil }}
}
func TestCommitInstallPersistsBeforeExchangeAndVerifiesActualBaseWithoutClearingRoot(t *testing.T) {
	f, plan := commitInstallFixture(t)
	rootBefore := commitSample(t, f.root)
	controlBefore := commitInode(t, filepath.Join(f.basePath, "etc/quickstart/storage/state"))
	parentBefore := commitInode(t, filepath.Join(f.basePath, "etc/quickstart"))
	hooks := commitInstallTestHooks(f.base)
	phases := []string{}
	synced := false
	hooks.Sync = func() error { synced = true; return unix.Syncfs(int(f.base.Fd())) }
	hooks.Phase = func(phase string, p commitInstallProof) error {
		phases = append(phases, phase)
		if phase == "writing" {
			if commitRead(t, f.basePath, "a") != "old-a" || p.BaseTree.digest != "" {
				t.Fatal("base changed or verification invented before durable phase")
			}
		} else if phase == "base-verified" {
			if !synced || commitSample(t, f.base) != plan.TargetSHA256 || p.BaseTree.digest == "" {
				t.Fatal("unverified physical result")
			}
		} else {
			t.Fatal(phase)
		}
		return nil
	}
	proof, e := installCommitTree(context.Background(), f.base, f.stage, plan, "user.overlay.", hooks)
	if e != nil {
		t.Fatal(e)
	}
	if len(phases) != 2 || phases[0] != "writing" || phases[1] != "base-verified" || proof.BaseTree.objects != int(plan.Objects) {
		t.Fatal("phase/result mismatch")
	}
	if commitRead(t, f.basePath, "a") != "new-a" || commitRead(t, f.basePath, "b") != "new-b" || commitRead(t, f.basePath, "etc/config/test") != "new-config" || commitRead(t, f.stagePath, "a") != "old-a" {
		t.Fatal("exchange or retained old payload incorrect")
	}
	if commitInode(t, filepath.Join(f.basePath, "etc/quickstart/storage/state")).Ino != controlBefore.Ino || commitInode(t, filepath.Join(f.basePath, "etc/quickstart")).Ino != parentBefore.Ino || commitRead(t, f.basePath, "etc/quickstart/storage/state") != "canonical" {
		t.Fatal("control subtree replaced")
	}
	if commitSample(t, f.root) != rootBefore {
		t.Fatal("installer changed or cleared original root")
	}
}
func TestCommitInstallPartialExchangeNeverRollsBackOrReplays(t *testing.T) {
	f, plan := commitInstallFixture(t)
	rootBefore := commitSample(t, f.root)
	writing := false
	phases := 0
	hooks := commitInstallTestHooks(f.base)
	hooks.Phase = func(phase string, _ commitInstallProof) error { phases++; writing = phase == "writing"; return nil }
	hooks.Check = func(ctx context.Context) error {
		if writing {
			v, e := os.ReadFile(filepath.Join(f.basePath, "a"))
			if e != nil {
				return e
			}
			if string(v) == "new-a" {
				return errors.New("stop after first actual base exchange")
			}
		}
		return ctx.Err()
	}
	if _, e := installCommitTree(context.Background(), f.base, f.stage, plan, "user.overlay.", hooks); e == nil {
		t.Fatal("partial exchange claimed success")
	}
	if commitRead(t, f.basePath, "a") != "new-a" || commitRead(t, f.basePath, "b") != "old-b" || phases != 1 {
		t.Fatal("partial effect was rolled back or completed")
	}
	if commitSample(t, f.root) != rootBefore {
		t.Fatal("partial base cleared root")
	}
	retries := 0
	next := commitInstallTestHooks(f.base)
	next.Phase = func(string, commitInstallProof) error { retries++; return nil }
	if _, e := installCommitTree(context.Background(), f.base, f.stage, plan, "user.overlay.", next); e == nil || retries != 0 {
		t.Fatal("partial stage replayed")
	}
}
func TestCommitInstallRejectsChangedInputAndFailedDurability(t *testing.T) {
	for _, mode := range []string{"base", "stage", "scope", "missing-parent", "writing-save", "sync", "readback"} {
		t.Run(mode, func(t *testing.T) {
			f, plan := commitInstallFixture(t)
			base := f.base
			hooks := commitInstallTestHooks(f.base)
			phases := []string{}
			hooks.Phase = func(phase string, _ commitInstallProof) error {
				phases = append(phases, phase)
				if mode == "writing-save" {
					return errors.New("intent not durable")
				}
				return nil
			}
			switch mode {
			case "base":
				commitFile(t, f.basePath, "a", "changed")
			case "stage":
				commitFile(t, f.stagePath, "a", "changed")
			case "scope":
				base = f.stage
			case "missing-parent":
				if e := os.Rename(filepath.Join(f.stagePath, "etc/quickstart"), filepath.Join(f.stagePath, "removed-parent")); e != nil {
					t.Fatal(e)
				}
				p, e := scanCommitTree(context.Background(), f.stage, "user.overlay.", &commitBudget{})
				if e != nil {
					t.Fatal(e)
				}
				plan.TargetSHA256 = p.digest
				plan.Objects = uint64(p.objects)
				plan.Bytes = p.bytes
			case "sync":
				hooks.Sync = func() error { return errors.New("sync not verified") }
			case "readback":
				hooks.Sync = func() error {
					commitFile(t, f.basePath, "a", "corrupted after install")
					return unix.Syncfs(int(f.base.Fd()))
				}
			}
			before := commitSample(t, f.base)
			if _, e := installCommitTree(context.Background(), base, f.stage, plan, "user.overlay.", hooks); e == nil {
				t.Fatal("unsafe install accepted")
			}
			for _, phase := range phases {
				if phase == "base-verified" {
					t.Fatal("unverified result published")
				}
			}
			if mode != "sync" && mode != "readback" && commitSample(t, f.base) != before {
				t.Fatal("qualification/durability failure changed base")
			}
			if commitRead(t, f.basePath, "etc/quickstart/storage/state") != "canonical" {
				t.Fatal("control changed")
			}
		})
	}
}
func TestCommitNoContentChangeStillRequiresOneDurableOwnerButDoesNotReplaceBaseInodes(t *testing.T) {
	f := commitTrees(t)
	commitFile(t, f.basePath, "keep", "same basis")
	before := commitInode(t, filepath.Join(f.basePath, "keep"))
	plan, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage))
	if e != nil {
		t.Fatal(e)
	}
	if plan.BaseSHA256 != plan.TargetSHA256 {
		t.Fatal("no-op staging changed content")
	}
	count := 0
	h := commitInstallTestHooks(f.base)
	h.Phase = func(string, commitInstallProof) error { count++; return nil }
	if _, e := installCommitTree(context.Background(), f.base, f.stage, plan, "user.overlay.", h); e != nil {
		t.Fatal(e)
	}
	if count != 2 || commitInode(t, filepath.Join(f.basePath, "keep")).Ino != before.Ino {
		t.Fatal("no-op replaced original or omitted result verification")
	}
}
