package freeze

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

const RootCleanupLVMProtocol = "quickstart-root-lvm-cleanup-guard-v1"

const RootDeleteLVMProtocol = "quickstart-root-lvm-delete-guard-v1"

type RootDeleteRequest struct {
	RootSnapshotRequest
	SnapshotUUID  string `json:"snapshotUuid"`
	TaskID        string `json:"taskId"`
	RestoreTaskID string `json:"restoreTaskId,omitempty"`
}

func (r RootDeleteRequest) validate() error {
	if err := r.RootSnapshotRequest.validate(); err != nil {
		return err
	}
	if r.RestoreTaskID != "" {
		b, e := hex.DecodeString(r.RestoreTaskID)
		if e != nil || len(b) != 32 {
			return errors.New("ROOT_CLEANUP_SCOPE_INVALID")
		}
	}
	id, err := hex.DecodeString(r.TaskID)
	if err != nil || len(id) != 32 || r.SnapshotUUID == r.Volume.UUID || !dmIdentity.MatchString("LVM-"+strings.ReplaceAll(r.Pool.VGUUID, "-", "")+strings.ReplaceAll(r.SnapshotUUID, "-", "")) {
		return errors.New("ROOT_DELETE_SCOPE_INVALID")
	}
	return nil
}
func (n Native) RootDeleteAvailable(ctx context.Context) error {
	return n.available(ctx, "recovery-root-lvm-delete-version", RootDeleteLVMProtocol)
}
func (n Native) RootCleanupAvailable(ctx context.Context) error {
	return n.available(ctx, "recovery-root-lvm-cleanup-version", RootCleanupLVMProtocol)
}
func (n Native) RootDelete(ctx context.Context, r RootDeleteRequest, pv, parent *os.File) error {
	if err := r.validate(); err != nil {
		return err
	}
	if r.RestoreTaskID != "" {
		if err := n.RootCleanupAvailable(ctx); err != nil {
			return err
		}
		return n.runRootGuard(ctx, "recovery-root-lvm-cleanup", RootCleanupLVMProtocol, r, pv, parent)
	}
	if err := n.RootDeleteAvailable(ctx); err != nil {
		return err
	}
	return n.runRootGuard(ctx, "recovery-root-lvm-delete", RootDeleteLVMProtocol, r, pv, parent)
}
func rootDeleteArgs(r RootDeleteRequest) []string {
	return []string{"lvremove", "--yes", "--select", "lv_uuid=" + r.SnapshotUUID + "&&vg_uuid=" + r.Pool.VGUUID, "--devices", r.PVPath, "--nohints", r.Pool.VGName}
}
func RunRootLVMDelete(ctx context.Context, r RootDeleteRequest) error {
	if err := r.validate(); err != nil {
		return err
	}
	if err := verifyRootExecution(ctx, r.RootSnapshotRequest); err != nil {
		return err
	}
	return runRootLVMCommand(ctx, r.RootSnapshotRequest, rootDeleteArgs(r))
}

func (n Native) RootRestoreAvailable(ctx context.Context) error {
	return n.available(ctx, "root-sandbox-restore-version", "quickstart-root-restore-copy-v1")
}
