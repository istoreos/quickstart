package sandboxapp

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// No effect method: the running application can qualify/read only.
type commitRuntime interface {
	CheckCommit(context.Context, ownership.SandboxRoot) error
	InspectCommit(context.Context, ownership.SandboxRoot) (sandboxboot.CommitBinding, error)
}

func (n Native) CheckCommit(ctx context.Context, root ownership.SandboxRoot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fw, err := sandboxboot.Audit(false)
	if err != nil {
		return err
	}
	if !fw.RootCommitCapable() || fw.ID() != root.FirmwareID {
		return errors.New("ROOT_COMMIT_BOOT_UNAVAILABLE: 当前固件尚未核实基础回写能力")
	}
	if err = sandboxboot.CheckBaseProvision(fw, root.BaseUUID); err != nil {
		return err
	}
	return sandboxboot.CheckCommitOverlayProfile()
}

func (n Native) InspectCommit(ctx context.Context, root ownership.SandboxRoot) (sandboxboot.CommitBinding, error) {
	var b sandboxboot.CommitBinding
	if err := n.CheckCommit(ctx, root); err != nil {
		return b, err
	}
	if err := (ext4.System{}).CheckNoPendingFstab(ctx); err != nil {
		return b, err
	}
	base, err := sandboxboot.SampleBase(ctx, root)
	if err != nil {
		return b, err
	}
	runtime, err := sandboxboot.CurrentRuntime()
	if err != nil {
		return b, err
	}
	if err = sandboxboot.CheckBaseRuntime(ctx, root, runtime, false); err != nil {
		return b, err
	}
	registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return b, err
	}
	fstab, err := sandboxboot.InspectCommitCurrent(ctx, root, registry, runtime, false)
	if err != nil {
		return b, err
	}
	if err = checkCommitContent(ctx, root.BaseUUID); err != nil {
		return b, err
	}
	return sandboxboot.CommitBinding{Base: base, Runtime: runtime, CurrentFstabSHA256: fstab}, nil
}

// Content qualification is read-only. Installed-runtime and boot identity stay
// enforced by InspectCommit before this step; this cannot authorize a plan.
func checkCommitContent(ctx context.Context, baseUUID string) error {
	err := sandboxboot.CheckCommitContent(ctx)
	if err == nil {
		return nil
	}
	var baseError *sandboxboot.CommitBaseContentError
	var node *sandboxboot.CommitUnsupportedNode
	if errors.As(err, &baseError) && errors.As(baseError.Err, &node) {
		if source, ok := (dockerapp.Native{}).RetainedBaseSource(ctx, baseUUID); ok && retainedCommitNode(source, node.Relative) {
			return errors.New("ROOT_COMMIT_RETAINED_DOCKER_SOURCE_UNSUPPORTED: 基础系统中仍保留迁移前的 Docker 数据目录，当前暂不支持对它执行回写。")
		}
	}
	return err
}

func retainedCommitNode(source, relative string) bool {
	if !strings.HasPrefix(source, "/overlay/upper/") || path.Clean(source) != source || relative == "" || path.Clean(relative) != relative || path.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, "../") {
		return false
	}
	root := strings.TrimPrefix(source, "/overlay/upper/")
	return relative == root || strings.HasPrefix(relative, root+"/")
}

func (n Service) compileCommit(ctx context.Context, s inventory.Snapshot, d MaintenanceDraft) (maintenanceParameters, error) {
	p, err := n.compileMaintenance(ctx, s, MaintenanceDraft{Action: "exit", ResourceID: d.ResourceID})
	if err != nil {
		return p, err
	}
	runtime, ok := n.Preparation.(commitRuntime)
	if !ok {
		return p, errors.New("ROOT_COMMIT_UNAVAILABLE")
	}
	if err = n.resetHeadroom(s, p.Root); err != nil {
		return p, err
	}
	binding, err := runtime.InspectCommit(ctx, p.Root)
	if err != nil {
		return p, err
	}
	if !binding.Valid(p.Root) {
		return p, errors.New("ROOT_COMMIT_BINDING_INVALID")
	}
	p.Action, p.Commit = "commit", &binding
	return p, nil
}
