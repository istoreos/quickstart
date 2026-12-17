package recovery

import (
	"context"
	"errors"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/guestfs"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
)

type OwnerPoints struct {
	Native hostapp.Native
	Store  hostapp.Store
}

func (n OwnerPoints) Sources(ctx context.Context, session string) ([]Source, error) {
	s, _, e := n.Store.Load()
	if e != nil {
		return nil, e
	}
	if s.Phase != "active" || s.Pool == nil {
		return []Source{}, nil
	}
	if _, e = n.Native.Check(ctx, s.Management); e != nil {
		return nil, e
	}
	if e = n.Native.CheckPool(ctx, *s.Pool); e != nil {
		return nil, e
	}
	envs, e := n.Native.ProtectionEnvironments(ctx, session)
	if e != nil {
		return nil, e
	}
	out := []Source{}
	hotplugError := (hotplug.Native{}).Ready(ctx)
	for _, env := range envs {
		v := Source{Owner: "lighthost", ID: env.ID, ResourceID: s.Pool.SourceID, Name: env.DisplayName, Kind: env.Kind, Generation: env.Generation, Consistency: "stopped", Coverage: []string{"所属模块的主机根卷及配置；具体以恢复点 scope 为准"}, Exclusions: []string{"外部 bind mount、单独挂载的自定义卷、外部数据库、未纳入根卷的设备数据"}}
		if env.ActualState != "running" && env.ActualState != "stopped" {
			v.Reason = "RECOVERY_ENVIRONMENT_STATE_UNKNOWN: 主机运行状态未核实"
		}
		if hotplugError != nil {
			v.BlockedActions = map[string]string{}
			for _, action := range []string{"create", "restore", "clone", "delete", "backup"} {
				v.BlockedActions[action] = hotplugError.Error()
			}
		}
		if env.Kind == "virtual_machine" && hotplugError == nil {
			if err := guestfs.Ready(ctx); err != nil {
				v.BlockedActions = map[string]string{"backup": err.Error()}
			}
			v.Coverage = []string{"单盘 VM 恢复点中已识别的单个 EXT4 文件系统；执行时再次核对"}
			v.Exclusions = []string{"EFI/BIOS/swap、非 EXT4、加密、来宾 LVM/RAID、多磁盘、多数据文件系统、外部挂载和根卷外配置"}
		}
		out = append(out, v)
	}
	return out, nil
}
func (n OwnerPoints) Points(ctx context.Context, session string, source Source) ([]Point, error) {
	if source.Owner != "lighthost" {
		return nil, errors.New("RECOVERY_OWNER_MISMATCH")
	}
	points, e := n.Native.ProtectionPoints(ctx, session, source.ID)
	if e != nil {
		return nil, e
	}
	out := []Point{}
	for _, p := range points {
		if p.Kind != "snapshot" {
			continue
		}
		out = append(out, Point{ID: p.ID, SourceID: p.EnvironmentID, Owner: "lighthost", Name: p.DisplayName, State: p.State, Consistency: p.Consistency, Scope: p.Scope, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339Nano), Reason: p.UnavailableReason, ManagedDiskCount: p.ManagedDiskCount})
	}
	return out, nil
}
func (n OwnerPoints) ExecutePoint(ctx context.Context, session, key string, source Source, d Draft, accepted func(string) error) (any, error) {
	if err := (hotplug.Native{}).Ready(ctx); err != nil {
		return nil, err
	}
	var op hostapp.ProtectionOperation
	var e error
	if d.Action == "create" {
		op, e = n.Native.CreateProtectionPoint(ctx, session, key, source.ID, d.Name)
	} else {
		actions := map[string]string{"restore": "restore_snapshot", "clone": "clone_snapshot", "delete": "delete_snapshot"}
		action, ok := actions[d.Action]
		if !ok {
			return nil, errors.New("RECOVERY_ACTION_UNSUPPORTED")
		}
		op, e = n.Native.ProtectionAction(ctx, session, key, d.PointID, source.ID, action, d.Name, source.Generation)
	}
	if e != nil {
		return nil, e
	}
	if e = accepted(op.ID); e != nil {
		return map[string]string{"operationId": op.ID}, e
	}
	deadline := time.NewTimer(10 * time.Minute)
	defer deadline.Stop()
	operationID := op.ID
	for {
		op, e = n.Native.ReadProtectionOperation(ctx, session, operationID)
		if e != nil {
			return map[string]string{"operationId": operationID}, e
		}
		switch op.State {
		case "failed", "cancelled":
			return map[string]string{"operationId": op.ID, "state": op.State}, errors.New("RECOVERY_OWNER_FAILED: 所属模块操作失败，请核对原操作；不会自动重试")
		case "succeeded":
			points, e := n.Points(ctx, session, source)
			return map[string]any{"operationId": op.ID, "points": points}, e
		}
		select {
		case <-ctx.Done():
			return map[string]string{"operationId": op.ID}, ctx.Err()
		case <-deadline.C:
			return map[string]string{"operationId": op.ID}, errors.New("RECOVERY_OWNER_PENDING: 所属模块仍在处理，请查询原操作")
		case <-time.After(time.Second):
		}
	}
}
