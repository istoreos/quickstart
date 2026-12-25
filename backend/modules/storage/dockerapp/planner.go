package dockerapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

var stepNames = []string{"登记并核对本次迁移", "准备并核对目标UUID挂载", "停止Docker并确认所有写入停止", "复制Docker数据（保留原目录）", "校验内容、硬链接与文件属性", "原子切换单一data-root", "核对后通过原生服务启动Docker", "核对Docker实际目录与容器记录"}

func backupPath(target string) (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(target), ".quickstart-docker-backup-"+hex.EncodeToString(nonce[:])), nil
}

func request(p Parameters) writeguard.Request {
	raw, _ := json.Marshal(p)
	return writeguard.Request{Action: "docker-migrate", Targets: []writeguard.Target{{ID: p.Target.ResourceID, Mode: "use"}}, Capabilities: []string{}, Parameters: raw}
}
func enough(value *string, required uint64) error {
	if value == nil {
		return nil
	}
	n, e := strconv.ParseUint(*value, 10, 64)
	if e != nil || n < required {
		return errors.New("DOCKER_SPACE_INSUFFICIENT: 目标可用空间不足，原数据保持不变")
	}
	return nil
}
func (s *Service) Preflight(ctx context.Context, d Draft, allowed bool) (Preview, error) {
	var result Preview
	var p Parameters
	var available *string
	resumePhase := ""
	plan, err := s.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		if e := s.provider.Prerequisites(ctx); e != nil {
			return writeguard.Request{}, e
		}
		state, raw, e := s.store.Load()
		if e != nil {
			return writeguard.Request{}, e
		}
		if d.Kind == "resume" {
			resumePhase = state.Phase
			if e = s.checkConfiguration(ctx, state); e != nil {
				return writeguard.Request{}, e
			}
			if len(raw) == 0 || state.Phase == "active" {
				return writeguard.Request{}, errors.New("DOCKER_NO_INTERRUPTED_HANDOFF")
			}
			p = state.Parameters
			if !validMode(p.Mode) {
				return writeguard.Request{}, errors.New("DOCKER_MODE_INVALID")
			}
			if !afterSwitch(state.Phase) && effectiveMode(p.Mode) != "switch" {
				if e = s.provider.CopyPrerequisites(ctx); e != nil {
					return writeguard.Request{}, e
				}
			}
			p.Kind = "resume"
			p.StateDigest = digest(raw)
			if e = checkProof(snapshot, p.Target, true); e != nil {
				return writeguard.Request{}, e
			}
			if state.Phase == "blocked" || state.Phase == "staging" || state.Phase == "stopped" || state.Phase == "copying" || state.Phase == "copied" || state.Phase == "verified" {
				if e = checkProof(snapshot, p.Source, false); e != nil {
					return writeguard.Request{}, e
				}
			}
			available, e = s.provider.Check(ctx, p.Target, state.Phase == "blocked" && effectiveMode(p.Mode) == "copy")
			if e != nil && !os.IsNotExist(e) {
				return writeguard.Request{}, e
			}
			return request(p), nil
		}
		if d.Kind != "migrate" || len(raw) > 0 && state.Phase != "active" {
			return writeguard.Request{}, errors.New("DOCKER_HANDOFF_REVIEW_REQUIRED: 先核对并继续原迁移")
		}
		mode := effectiveMode(d.Mode)
		if !validMode(mode) {
			return writeguard.Request{}, errors.New("DOCKER_MODE_INVALID")
		}
		if mode != "switch" {
			if e = s.provider.CopyPrerequisites(ctx); e != nil {
				return writeguard.Request{}, e
			}
		}
		runtime, e := s.provider.Inspect(ctx)
		if e != nil {
			return writeguard.Request{}, e
		}
		if !runtime.Running {
			return writeguard.Request{}, errors.New("DOCKER_RUNTIME_UNKNOWN: 请先启动Docker以核实驱动和容器清单；已中断的迁移可按原记录继续")
		}
		if e = supportedRuntime(runtime); e != nil {
			return writeguard.Request{}, e
		}
		source, e := filesystemAt(snapshot, runtime.Path)
		if e != nil {
			return writeguard.Request{}, e
		}
		mount, root, inode, e := s.provider.Directory(ctx, runtime.Path)
		if e != nil {
			return writeguard.Request{}, e
		}
		p.Source, e = proof(snapshot, source.ID, runtime.Path, mount, root, false)
		if e != nil {
			return writeguard.Request{}, e
		}
		p.Source.Inode = inode
		if e = s.provider.VerifyStorage(ctx, p.Source, runtime.Driver, false); e != nil {
			return writeguard.Request{}, e
		}
		target, ok := snapshot.Resource(d.ResourceID)
		if !ok {
			return writeguard.Request{}, errors.New("DOCKER_TARGET_MISSING")
		}
		mount = d.MountPoint
		if mount == "" {
			if len(target.Mounts) > 0 {
				mount = target.Mounts[0]
			} else {
				mount = "/mnt/quickstart-docker-" + target.Identity.UUID
			}
		}
		parent, _ := snapshot.Resource(firstParent(target))
		if parent.Kind == "lv" && parent.Details["systemVolumePurpose"] == "generic" && (len(target.Mounts) != 1 || target.Mounts[0] != mount) {
			return writeguard.Request{}, errors.New("DOCKER_GENERIC_MOUNT_REQUIRED: 请先核实通用卷已挂载，再迁移 Docker")
		}
		path := d.Path
		if path == "" {
			path = filepath.Join(mount, "docker")
		}
		if !appmount.Clean(mount) || !appmount.Clean(path) || !appmount.Within(path, mount) || path == mount || !separate(path, runtime.Path) {
			return writeguard.Request{}, errors.New("DOCKER_TARGET_PATH_CONFLICT")
		}
		if strings.Contains(mount, "'") {
			return writeguard.Request{}, errors.New("DOCKER_MOUNT_PATH_UNSUPPORTED: 挂载位置暂不支持单引号，请选择其他挂载位置；data-root目录名称可以包含单引号")
		}
		root = "/"
		inode = 0
		if len(target.Mounts) > 0 {
			actual, actualRoot, actualInode, e := s.provider.Directory(ctx, path)
			if os.IsNotExist(e) {
				actual, actualRoot, _, e = s.provider.Directory(ctx, mount)
			} else {
				inode = actualInode
			}
			if e != nil {
				return writeguard.Request{}, e
			}
			if actual != mount {
				return writeguard.Request{}, errors.New("DOCKER_MOUNT_POINT_CHANGED")
			}
			root = actualRoot
		}
		p.Target, e = proof(snapshot, d.ResourceID, path, mount, root, true)
		if e != nil {
			return writeguard.Request{}, e
		}
		p.Target.Inode = inode
		if p.Target.UUID == p.Source.UUID {
			return writeguard.Request{}, errors.New("DOCKER_TARGET_SAME_FILESYSTEM")
		}
		contents, e := s.provider.InspectTarget(ctx, p.Target, runtime)
		if e != nil {
			return writeguard.Request{}, e
		}
		p.Mode = mode
		if contents.Empty {
			p.TargetContents = "empty"
		} else if contents.DockerData {
			p.TargetContents = "docker"
		} else {
			p.TargetContents = "other"
		}
		switch mode {
		case "copy":
			if !contents.Empty {
				return writeguard.Request{}, errors.New("APP_VOLUME_TARGET_NOT_EMPTY: 可选择仅切换到已有Docker数据，或明确保留目标旧内容后覆盖迁移")
			}
		case "switch":
			if contents.Empty && !runtime.WorkloadKnown {
				return writeguard.Request{}, errors.New("DOCKER_WORKLOAD_UNKNOWN: 无法核实当前 Docker 数据；请迁移当前数据，或重新读取状态")
			}
			if !contents.Empty && !contents.DockerData {
				return writeguard.Request{}, errors.New("DOCKER_TARGET_NOT_DOCKER: 非空目标不是已核实的Docker目录")
			}
			p.TargetContainerIDs = contents.ContainerIDs
		case "replace":
			if contents.Empty {
				return writeguard.Request{}, errors.New("DOCKER_TARGET_EMPTY: 空目标请直接选择迁移当前数据")
			}
			p.BackupPath, e = backupPath(path)
			if e != nil {
				return writeguard.Request{}, e
			}
		}
		if runtime.Bytes > (^uint64(0)-16*1024*1024)/2 {
			return writeguard.Request{}, errors.New("DOCKER_DATA_SIZE_INVALID")
		}
		p.Kind, p.Runtime, p.StateDigest = "migrate", runtime, digest(raw)
		if mode == "switch" {
			p.RequiredBytes = 16 * 1024 * 1024
		} else {
			p.RequiredBytes = runtime.Bytes + runtime.Bytes/10 + 16*1024*1024
		}
		available, e = s.provider.Check(ctx, p.Target, contents.Empty)
		if e != nil {
			return writeguard.Request{}, e
		}
		if e = enough(available, p.RequiredBytes); e != nil {
			return writeguard.Request{}, e
		}
		return request(p), nil
	})
	if err != nil {
		return result, err
	}
	labels := stepNames
	if effectiveMode(p.Mode) == "switch" {
		labels = []string{"登记并核对目标Docker目录", "准备并核对目标UUID挂载", stepNames[2], "确认无需复制，原目录保留", stepNames[5], stepNames[6], "核对新目录与目标容器清单"}
	}
	if effectiveMode(p.Mode) == "replace" {
		labels = []string{stepNames[0], "保留目标旧内容并准备空目录", stepNames[2], stepNames[3], stepNames[4], stepNames[5], stepNames[6], stepNames[7]}
	}
	if p.Kind == "resume" && afterSwitch(resumePhase) {
		labels = []string{"核对原迁移记录，继续新目录", "核对目标UUID真实挂载（不再复制旧目录）", stepNames[5], stepNames[6], stepNames[7]}
	}
	return Preview{Plan: plan, Source: p.Source, Target: p.Target, RequiredBytes: p.RequiredBytes, AvailableBytes: available, Steps: labels, Confirmation: p.Target.Path, Mode: effectiveMode(p.Mode), TargetContents: p.TargetContents, BackupPath: p.BackupPath}, nil
}
func (s *Service) Status(ctx context.Context) Status {
	result := Status{}
	runtime, err := s.provider.InspectStatus(ctx)
	if err == nil {
		result.Runtime = &runtime
	} else {
		result.Reason = err.Error()
	}
	if e := s.provider.Prerequisites(ctx); e != nil {
		result.Reason = e.Error()
	} else {
		result.CanPlan = err == nil && runtime.Running
		if err == nil && !runtime.Running {
			result.Reason = "Docker已停止；新迁移需要先读取运行中的驱动与容器清单。中断迁移可按原记录继续。"
		} else if err == nil && runtime.Running {
			if runtimeErr := supportedRuntime(runtime); runtimeErr != nil {
				result.CanPlan = false
				result.Reason = runtimeErr.Error()
			}
		}
	}
	state, raw, err := s.store.Load()
	if err != nil {
		result.Reason = err.Error()
		return result
	}
	if len(raw) == 0 {
		return result
	}
	result.Handoff = &state
	result.Recovery = recovery(state)
	if e := s.checkConfiguration(ctx, state); e != nil {
		result.CanPlan = false
		result.Reason = e.Error()
		result.Recovery = "旧登记与当前配置不一致，停止继续旧任务；保留全部数据与记录。请在原生服务设置中核对当前目录，不会自动回退。"
		return result
	}
	if state.Phase != "active" {
		if result.Reason == "" {
			result.Reason = "迁移尚未完成；QuickStart 暂停继续旧任务，原生服务启动由 Docker 自行管理"
		}
		// Continuing an accepted migration can be necessary while the old
		// daemon is stopped or unreadable. Its persisted intent is authoritative.
		if s.provider.Prerequisites(ctx) == nil {
			result.CanPlan = true
		}
		return result
	}
	_, err = s.provider.Check(ctx, state.Parameters.Target, false)
	if err == nil && result.Runtime != nil && runtime.Running && runtime.Path == state.Parameters.Target.Path {
		err = supportedRuntime(runtime)
		if err == nil && runtime.Driver != state.Parameters.Runtime.Driver {
			err = errors.New("DOCKER_RUNTIME_VERIFICATION_FAILED: 存储驱动已变化")
		}
		if err == nil {
			err = s.provider.VerifyStorage(ctx, state.Parameters.Target, runtime.Driver, true)
		}
	}
	result.Ready = err == nil && result.Runtime != nil && runtime.Running && runtime.Path == state.Parameters.Target.Path
	if err != nil {
		result.Reason = err.Error()
	}
	return result
}
func recovery(state State) string {
	switch state.Phase {
	case "active":
		if effectiveMode(state.Parameters.Mode) == "replace" {
			return "新目录已投入使用；原目录及目标旧内容的保留副本均在。两处可能已有不同写入，不提供自动回退。"
		}
		return "新目录已投入使用；原目录保留。两处可能已有不同写入，不提供自动回退。"
	case "switching", "switched", "starting":
		return "不再从旧目录复制或自动回退。核对新UUID挂载与data-root后，仅继续新目录的启动验证；保留两处数据，必要时分别备份后恢复。"
	case "staging":
		return "目标旧数据正在移入保留目录；核对目标UUID后继续原任务。不要删除保留目录或手工移动数据。"
	default:
		if effectiveMode(state.Parameters.Mode) == "switch" {
			return fmt.Sprintf("当前阶段：%s。原目录保留；继续只会切换目标路径，不会复制旧数据。不要手工启动两处数据。", state.Phase)
		}
		return fmt.Sprintf("当前阶段：%s。原目录保留，目标可能含部分复制；继续会先停止Docker，再校验来源与目标后完成复制。不要手工启动两处数据。", state.Phase)
	}
}
func (s *Service) Apply(ctx context.Context, plan execution.Plan, key, confirmation string, ack, allowed bool) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	if old, err := s.tasks.LookupKey(key); err == nil {
		if old.Plan.Request.Action != "docker-migrate" {
			return execution.Task{}, errors.New("IDEMPOTENCY_CONFLICT")
		}
		return s.tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "原任务", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(err) {
		return execution.Task{}, err
	}
	var p Parameters
	if plan.Request.Action != "docker-migrate" || json.Unmarshal(plan.Request.Parameters, &p) != nil || !ack || confirmation != p.Target.Path || !validParameters(p) {
		return execution.Task{}, errors.New("DOCKER_CONFIRMATION_INVALID")
	}
	return s.tasks.Submit(ctx, plan, key, allowed, s.steps(p))
}
