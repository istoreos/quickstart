package sandboxboot

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// Installation's Check must not compare against the old base after its first
// exchange. It continuously checks the original authority and pinned scope;
// the complete old/new base checks belong to the effect phase boundaries.
func (o *rootCommitOperation) execute(ctx context.Context, majorMinor string) (result error) {
	defer func() {
		if result != nil {
			result = errors.Join(result, o.fail())
		}
	}()
	rootDir, err := appmount.Open(Stage, false)
	if err != nil {
		return err
	}
	defer rootDir.Close()
	upper, err := appmount.OpenAt(rootDir, "upper", false)
	if err != nil {
		return err
	}
	defer upper.Close()
	work, err := appmount.OpenAt(rootDir, "work", false)
	if err != nil {
		return err
	}
	defer work.Close()
	base, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return err
	}
	defer base.Close()
	backing, err := appmount.Open("/overlay", false)
	if err != nil {
		return err
	}
	defer backing.Close()
	pinned := []*os.File{rootDir, upper, work, base, backing}
	paths := []string{Stage, Stage + "/upper", Stage + "/work", "/overlay/upper", "/overlay"}
	var original [5]unix.Stat_t
	var mounts [5]uint64
	for i, f := range pinned {
		if unix.Fstat(int(f.Fd()), &original[i]) != nil {
			return commitError()
		}
		mounts[i], err = resetMountID(int(f.Fd()), "")
		if err != nil {
			return err
		}
	}
	admit := func(ctx context.Context) error {
		if e := o.check(ctx); e != nil {
			return e
		}
		if e := verifyMount(Stage, majorMinor); e != nil {
			return e
		}
		if e := CheckMarker(Stage, o.root); e != nil {
			return e
		}
		for i, p := range paths {
			f, e := appmount.Open(p, false)
			if e != nil {
				return e
			}
			var actual unix.Stat_t
			e = unix.Fstat(int(f.Fd()), &actual)
			mount, mountError := resetMountID(int(f.Fd()), "")
			f.Close()
			if e != nil || mountError != nil || mount != mounts[i] || actual.Dev != original[i].Dev || actual.Ino != original[i].Ino || actual.Mode != original[i].Mode {
				return errors.New("ROOT_COMMIT_TOP_DIRECTORY_CHANGED")
			}
		}
		if o.intent.Commit.Phase != "requested" {
			return (commitFenceStore{}).check(&o.intent)
		}
		return (commitFenceStore{}).check(nil)
	}
	if err = admit(ctx); err != nil {
		return err
	}
	if err = o.facts(ctx, true); err != nil {
		return err
	}
	registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
	if err != nil {
		return err
	}
	view, err := InspectCommitCurrent(ctx, o.root, registry, o.intent.Commit.Binding.Runtime, true)
	if err != nil {
		return err
	}
	if view != o.intent.Commit.Binding.CurrentFstabSHA256 {
		return errors.New("ROOT_COMMIT_CURRENT_CONFIG_CHANGED")
	}
	// The v5 artifact uses the reviewed mount_root without userxattr or layer
	// redirection; unsupported private overlay attributes stop the full scanner.
	const namespace = "trusted.overlay."
	o.intent.Commit.Phase = "staging"
	o.intent.Commit.BootID = o.boot
	if err = o.save(); err != nil {
		return err
	}
	if err = (commitFenceStore{}).create(o.intent); err != nil {
		return err
	}
	// Never adopt an existing envelope or clean it on failure. It preserves
	// displaced old entries for diagnostics after any partial base installation.
	name := ".quickstart-commit-" + o.intent.TaskID
	if err = unix.Mkdirat(int(backing.Fd()), name, 0700); err != nil {
		return err
	}
	envelope, err := appmount.OpenAt(backing, name, false)
	if err != nil {
		return err
	}
	defer envelope.Close()
	if err = unix.Fchmod(int(envelope.Fd()), 0700); err != nil {
		return err
	}
	for _, n := range []string{"upper", "work"} {
		if err = unix.Mkdirat(int(envelope.Fd()), n, 0700); err != nil {
			return err
		}
	}
	if err = backing.Sync(); err != nil {
		return err
	}
	stage, err := appmount.OpenAt(envelope, "upper", false)
	if err != nil {
		return err
	}
	defer stage.Close()
	stageWork, err := appmount.OpenAt(envelope, "work", false)
	if err != nil {
		return err
	}
	defer stageWork.Close()
	stageAdmit := func(ctx context.Context) error {
		if e := admit(ctx); e != nil {
			return e
		}
		var st unix.Stat_t
		if unix.Fstat(int(envelope.Fd()), &st) != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&07777 != 0700 {
			return errors.New("ROOT_COMMIT_PRIVATE_STAGE_CHANGED")
		}
		current, e := appmount.OpenAt(backing, name, false)
		if e != nil {
			return e
		}
		defer current.Close()
		var actual unix.Stat_t
		if unix.Fstat(int(current.Fd()), &actual) != nil || actual.Dev != st.Dev || actual.Ino != st.Ino {
			return commitError()
		}
		return nil
	}
	plan, err := stageCommitTree(ctx, base, upper, stage, namespace, commitStageHooks{Check: stageAdmit, Sync: func() error { return unix.Syncfs(int(backing.Fd())) }})
	if err != nil {
		return err
	}
	_, generation, err := (baseGenerationStore{}).load(o.root)
	if err != nil {
		return err
	}
	phase := func(phase string, proof commitInstallProof) error {
		if e := o.facts(ctx, true); e != nil {
			return e
		}
		switch phase {
		case "writing":
			source, e := scanCommitTree(ctx, upper, namespace, &commitBudget{})
			if e != nil {
				return e
			}
			if source.digest != proof.Plan.SourceSHA256 {
				return errors.New("ROOT_COMMIT_SOURCE_CHANGED_BEFORE_WRITE")
			}
			b, e := sampleActualBase(ctx, o.root)
			if e != nil {
				return e
			}
			if !o.intent.Commit.Binding.Base.Compatible(b) {
				return errors.New("ROOT_COMMIT_BASE_CHANGED_BEFORE_WRITE")
			}
			current, e := InspectCommitCurrent(ctx, o.root, registry, o.intent.Commit.Binding.Runtime, true)
			if e != nil {
				return e
			}
			if current != o.intent.Commit.Binding.CurrentFstabSHA256 {
				return errors.New("ROOT_COMMIT_CURRENT_CONFIG_CHANGED")
			}
			o.intent.Commit.Phase = "writing"
			o.intent.Commit.Progress = &RootCommitProgress{SourceSHA256: proof.Plan.SourceSHA256, TargetSHA256: proof.Plan.TargetSHA256, Objects: proof.Plan.Objects}
		case "base-verified":
			b := BaseIdentity{Version: 1, FirmwareID: o.root.FirmwareID, BaseUUID: o.root.BaseUUID, Digest: generationDigest(proof.BaseTree.digest, o.intent.TaskID), Objects: proof.BaseTree.objects, Bytes: proof.BaseTree.bytes}
			if e := b.Validate(); e != nil {
				return e
			}
			if e := CheckBaseRuntime(ctx, o.root, o.intent.Commit.Binding.Runtime, true); e != nil {
				return e
			}
			config, e := inspectFixedCommitView(ctx, o.root, registry, o.intent.Commit.Binding.Runtime, true, false)
			if e != nil {
				return e
			}
			if config != o.intent.Commit.Binding.CurrentFstabSHA256 {
				return errors.New("ROOT_COMMIT_BASE_CONFIG_READBACK_CHANGED")
			}
			o.intent.Commit.Phase = "base-verified"
			o.intent.Commit.Progress.ResultBase = &b
			o.intent.Commit.Progress.VerifiedObjects = proof.Plan.Objects
		default:
			return errors.New("ROOT_COMMIT_INSTALL_PHASE_UNKNOWN")
		}
		if e := o.save(); e != nil {
			return e
		}
		if phase == "base-verified" {
			_, e := (baseGenerationStore{}).publish(o.fw, o.intent, proof, generation)
			return e
		}
		return nil
	}
	if _, err = installCommitTree(ctx, base, stage, plan, namespace, commitInstallHooks{Check: stageAdmit, Phase: phase, Sync: func() error { return unix.Syncfs(int(backing.Fd())) }}); err != nil {
		return err
	}
	// Old payload cleanup is distinct from original root cleanup. A failure in
	// either keeps the verified base fact and retains the original task/fence.
	if _, err = clearRootUpperWork(ctx, stage, stageWork, rootResetHooks{Admit: stageAdmit, Phase: func(string, rootResetProgress) error { return o.facts(ctx, true) }, Sync: func() error { return unix.Syncfs(int(backing.Fd())) }}); err != nil {
		return err
	}
	cleanupPhase := func(phase string, progress rootResetProgress) error {
		if e := o.facts(ctx, true); e != nil {
			return e
		}
		b, e := sampleActualBase(ctx, o.root)
		if e != nil {
			return e
		}
		if o.intent.Commit.Progress.ResultBase == nil || !o.intent.Commit.Progress.ResultBase.Compatible(b) {
			return errors.New("ROOT_COMMIT_NEW_BASE_CHANGED")
		}
		if e = CheckBaseRuntime(ctx, o.root, o.intent.Commit.Binding.Runtime, true); e != nil {
			return e
		}
		config, e := inspectFixedCommitView(ctx, o.root, registry, o.intent.Commit.Binding.Runtime, true, false)
		if e != nil {
			return e
		}
		if config != o.intent.Commit.Binding.CurrentFstabSHA256 {
			return errors.New("ROOT_COMMIT_BASE_CONFIG_READBACK_CHANGED")
		}
		switch phase {
		case "writing":
			source, e := scanCommitTree(ctx, upper, namespace, &commitBudget{})
			if e != nil {
				return e
			}
			if source.digest != plan.SourceSHA256 {
				return errors.New("ROOT_COMMIT_SOURCE_CHANGED_BEFORE_CLEAR")
			}
			o.intent.Commit.Phase = "clearing"
		case "prepared":
			if e = (commitFenceStore{}).finish(o.intent, progress); e != nil {
				return e
			}
			o.intent.Commit.Phase = "prepared"
		default:
			return errors.New("ROOT_COMMIT_CLEANUP_PHASE_UNKNOWN")
		}
		o.intent.Commit.Cleanup = &progress
		return o.save()
	}
	_, err = clearRootUpperWork(ctx, upper, work, rootResetHooks{Admit: admit, Phase: cleanupPhase, Sync: func() error { return unix.Syncfs(int(upper.Fd())) }})
	return err
}
