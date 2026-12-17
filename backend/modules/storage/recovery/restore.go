package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type RestoreDraft struct {
	BackupID    string         `json:"backupId"`
	Destination DirectoryDraft `json:"destination"`
}
type RestoreParameters struct {
	Backup      BackupJob         `json:"backup"`
	Destination appvolume.Binding `json:"destination"`
}
type RestorePreview struct {
	Plan         execution.Plan    `json:"plan"`
	Parameters   RestoreParameters `json:"parameters"`
	Confirmation string            `json:"confirmation"`
	Impact       string            `json:"impact"`
}

func (b *Backups) compileRestore(ctx context.Context, d RestoreDraft) (RestoreParameters, error) {
	var p RestoreParameters
	if e := b.engine.Capabilities(ctx); e != nil {
		return p, e
	}
	b.mu.Lock()
	st, _, e := b.load()
	b.mu.Unlock()
	if e != nil {
		return p, e
	}
	if len(st.Restores) >= 128 {
		return p, errors.New("BACKUP_RESTORE_RECORD_LIMIT")
	}
	for _, job := range st.Jobs {
		if job.ID == d.BackupID {
			p.Backup = job
			break
		}
	}
	if p.Backup.State != "succeeded" || p.Backup.Result.RevisionID == "" || !p.Backup.Result.Verified {
		return p, errors.New("BACKUP_REVISION_NOT_VERIFIED")
	}
	if p.Destination, _, e = BindDirectory(ctx, b.reader, d.Destination.ResourceID, d.Destination.Path); e != nil {
		return p, e
	}
	if source := p.Backup.Parameters.Source; source.Owner == "system" {
		for _, ancestor := range p.Destination.Ancestry {
			if strings.HasPrefix(ancestor, source.ResourceID+"|") {
				return p, errors.New("RESTORE_DESTINATION_ON_SOURCE: 独立恢复位置不能位于原系统卷")
			}
		}
	}
	if overlap(p.Destination.Path, p.Backup.Parameters.Repository.Path) || overlap(p.Destination.Path, p.Backup.Parameters.Workspace.Path) {
		return p, errors.New("RESTORE_DESTINATION_OVERLAP: 独立恢复目录不能与仓库或临时工作区互相包含")
	}
	destination, _, e := OpenDirectory(ctx, b.reader, p.Destination)
	if e != nil {
		return p, e
	}
	defer destination.Close()
	if e = directoryEmpty(destination); e != nil {
		return p, e
	}
	repo, _, e := OpenDirectory(ctx, b.reader, p.Backup.Parameters.Repository)
	if e != nil {
		return p, e
	}
	defer repo.Close()
	id, e := b.engine.Probe(ctx, repo, nil)
	if e != nil {
		return p, e
	}
	if id != p.Backup.Result.RepositoryID {
		return p, errors.New("BACKUP_REPOSITORY_IDENTITY_CHANGED")
	}
	return p, nil
}
func (b *Backups) PreviewRestore(ctx context.Context, d RestoreDraft, allowed bool) (RestorePreview, error) {
	if !allowed {
		return RestorePreview{}, errors.New("PERMISSION_DENIED")
	}
	p, e := b.compileRestore(ctx, d)
	if e != nil {
		return RestorePreview{}, e
	}
	raw, _ := json.Marshal(p)
	plan, e := b.tasks.Preflight(ctx, writeguard.Request{Action: "backup-restore", Targets: backupTargets(writeguard.Target{ID: p.Backup.Parameters.Repository.ResourceID, Mode: "use"}, writeguard.Target{ID: p.Destination.ResourceID, Mode: "use"}, writeguard.Target{ID: p.Backup.Parameters.Workspace.ResourceID, Mode: "use"}), Parameters: raw}, true)
	return RestorePreview{Plan: plan, Parameters: p, Confirmation: "确认恢复到独立空目录", Impact: "只写入已确认的独立空目录。保留原数据、恢复点与仓库版本；失败保留部分恢复结果供核对。完成后独立读回文件并按清单校验，不会自动启动恢复出的应用。"}, e
}
func (b *Backups) saveRestore(job RestoreJob) error {
	return b.update(func(st *BackupState) error {
		for i := range st.Restores {
			if st.Restores[i].ID == job.ID {
				st.Restores[i] = job
				return nil
			}
		}
		st.Restores = append(st.Restores, job)
		return nil
	})
}
func (b *Backups) ApplyRestore(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	var p RestoreParameters
	if plan.Request.Action != "backup-restore" || json.Unmarshal(plan.Request.Parameters, &p) != nil {
		return execution.Task{}, errors.New("RESTORE_PLAN_INVALID")
	}
	if !acknowledged || confirmation != "确认恢复到独立空目录" {
		return execution.Task{}, errors.New("RESTORE_CONFIRMATION_REQUIRED")
	}
	var job RestoreJob
	step := execution.Step{Name: "独立恢复目录并按清单读回校验", Run: func(ctx context.Context) (resultError error) {
		fresh, e := b.compileRestore(ctx, RestoreDraft{BackupID: p.Backup.ID, Destination: DirectoryDraft{ResourceID: p.Destination.ResourceID, Path: p.Destination.Path}})
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(fresh, p) {
			return errors.New("RESTORE_SCOPE_CHANGED")
		}
		job = RestoreJob{ID: lease.TaskID(ctx), BackupID: p.Backup.ID, Destination: p.Destination, State: "running", UpdatedAt: time.Now().UTC()}
		if e = b.saveRestore(job); e != nil {
			return e
		}
		worker, cancel := context.WithTimeout(ctx, 2*time.Hour)
		b.mu.Lock()
		b.active[job.ID] = cancel
		b.mu.Unlock()
		defer func() {
			cause := worker.Err()
			cancel()
			b.mu.Lock()
			delete(b.active, job.ID)
			b.mu.Unlock()
			if resultError != nil {
				job.State = "failed"
				job.Error = resultError.Error()
				if cause == context.Canceled {
					job.State = "cancelled"
				}
			}
			job.UpdatedAt = time.Now().UTC()
			resultError = errors.Join(resultError, b.saveRestore(job))
		}()
		workspace, _, e := OpenDirectory(worker, b.reader, p.Backup.Parameters.Workspace)
		if e != nil {
			return e
		}
		defer workspace.Close()
		root, e := os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", workspace.Fd()))
		if e != nil {
			return e
		}
		defer root.Close()
		name := ".quickstart-restore-" + job.ID
		if e = root.Mkdir(name, 0700); e != nil {
			return e
		}
		defer func() {
			if e := b.removeRestoreWorkspace(context.WithoutCancel(ctx), p.Backup.Parameters.Workspace, name); e != nil {
				resultError = errors.Join(resultError, e)
			}
		}()
		state, e := root.Open(name)
		if e != nil {
			return e
		}
		defer state.Close()
		repo, _, e := OpenDirectory(worker, b.reader, p.Backup.Parameters.Repository)
		if e != nil {
			return e
		}
		defer repo.Close()
		destination, _, e := OpenDirectory(worker, b.reader, p.Destination)
		if e != nil {
			return e
		}
		defer destination.Close()
		if e = directoryEmpty(destination); e != nil {
			return e
		}
		e = lease.Run(worker, "读取备份版本、写入独立目录并逐文件校验", func() error {
			proof, e := b.engine.RestoreAndVerify(worker, repo, state, destination, p.Backup.Result.RepositoryID, p.Backup.Result.RevisionID)
			if e == nil {
				job.Proof = &proof
			}
			return e
		})
		if e != nil {
			return e
		}
		job.State = "succeeded"
		return nil
	}, Response: func() json.RawMessage { raw, _ := json.Marshal(job); return raw }}
	return b.tasks.Submit(ctx, plan, key, true, []execution.Step{step})
}
func (b *Backups) removeRestoreWorkspace(ctx context.Context, binding appvolume.Binding, name string) error {
	file, _, e := OpenDirectory(ctx, b.reader, binding)
	if e != nil {
		return e
	}
	defer file.Close()
	const prefix = ".quickstart-restore-"
	if len(name) != len(prefix)+64 || name[:len(prefix)] != prefix || !backupTaskID.MatchString(name[len(prefix):]) {
		return errors.New("RESTORE_WORKSPACE_ID_INVALID")
	}
	// Reuse the mount boundary check; this directory has no legitimate mounts.
	if e = noNestedMounts(filepath.Join(binding.Path, name)); e != nil {
		return e
	}
	root, e := os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", file.Fd()))
	if e != nil {
		return e
	}
	defer root.Close()
	return root.RemoveAll(name)
}
