package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/guestfs"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

const BackupStatePath = "/etc/quickstart/storage/backups.json"

var backupTaskID = regexp.MustCompile(`^[a-f0-9]{64}$`)

type DirectoryDraft struct {
	ResourceID string `json:"resourceId"`
	Path       string `json:"path"`
}
type BackupDraft struct {
	Owner      string         `json:"owner"`
	SourceID   string         `json:"sourceId"`
	PointID    string         `json:"pointId"`
	Workspace  DirectoryDraft `json:"workspace"`
	Repository DirectoryDraft `json:"repository"`
	Roots      []string       `json:"roots"`
	Initialize bool           `json:"initialize"`
}
type BackupParameters struct {
	Source       Source            `json:"source"`
	Point        Point             `json:"point"`
	Workspace    appvolume.Binding `json:"workspace"`
	Repository   appvolume.Binding `json:"repository"`
	Roots        []string          `json:"roots"`
	Initialize   bool              `json:"initialize"`
	RepositoryID string            `json:"repositoryId,omitempty"`
	GuestPolicy  string            `json:"guestPolicy,omitempty"`
}
type BackupJob struct {
	ID         string           `json:"id"`
	Parameters BackupParameters `json:"parameters"`
	State      string           `json:"state"`
	Result     BackupResult     `json:"result"`
	CreatedAt  time.Time        `json:"createdAt"`
	UpdatedAt  time.Time        `json:"updatedAt"`
	Error      string           `json:"error,omitempty"`
}
type RestoreJob struct {
	ID          string            `json:"id"`
	BackupID    string            `json:"backupId"`
	Destination appvolume.Binding `json:"destination"`
	State       string            `json:"state"`
	Proof       *FileVerification `json:"proof,omitempty"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	Error       string            `json:"error,omitempty"`
}
type BackupState struct {
	Version  int          `json:"version"`
	Jobs     []BackupJob  `json:"jobs"`
	Restores []RestoreJob `json:"restores"`
}
type BackupStatus struct {
	State     BackupState `json:"state"`
	Available bool        `json:"available"`
	Reason    string      `json:"reason,omitempty"`
	Coverage  string      `json:"coverage"`
}

const backupCoverage = "只备份所选目录的文件内容、权限和链接，不含外部挂载、特殊文件、ACL/扩展属性/原UID/GID/时间及根卷外的主机配置。仓库检查与恢复文件校验分别记录；应用运行仍由所属模块验证。"

type Backups struct {
	reader Reader
	tasks  *execution.Manager
	points PointProvider
	engine Engine
	store  statefile.Store
	mu     sync.Mutex
	active map[string]context.CancelFunc
}

func NewBackups(reader Reader, tasks *execution.Manager, points PointProvider, engine Engine, path string) *Backups {
	return &Backups{reader: reader, tasks: tasks, points: points, engine: engine, store: statefile.Store{Path: path, Limit: 1024 * 1024}, active: map[string]context.CancelFunc{}}
}
func (b *Backups) load() (BackupState, []byte, error) {
	var st BackupState
	raw, e := b.store.Load(&st)
	if e != nil {
		return st, nil, e
	}
	if raw == nil {
		st = BackupState{Version: 1, Jobs: []BackupJob{}, Restores: []RestoreJob{}}
	}
	if st.Version != 1 || st.Jobs == nil || st.Restores == nil || len(st.Jobs) > 128 || len(st.Restores) > 128 {
		return st, nil, errors.New("BACKUP_STATE_INVALID")
	}
	ids := map[string]bool{}
	validPhase := func(v string) bool {
		switch v {
		case "preparing", "running", "succeeded", "failed", "cancelled", "interrupted":
			return true
		}
		return false
	}
	for _, job := range st.Jobs {
		p := job.Parameters
		roots, e := canonicalRoots(p.Roots)
		if !backupTaskID.MatchString(job.ID) || ids[job.ID] || !validPhase(job.State) || !appvolume.ValidBinding(p.Workspace) || !appvolume.ValidBinding(p.Repository) || overlap(p.Workspace.Path, p.Repository.Path) || p.Point.SourceID != p.Source.ID || p.Point.Owner != p.Source.Owner || e != nil || !reflect.DeepEqual(roots, p.Roots) {
			return st, nil, errors.New("BACKUP_RECORD_INVALID")
		}
		if job.State == "succeeded" && (!job.Result.Verified || !engineCode.MatchString(job.Result.RevisionID) || !engineCode.MatchString(job.Result.RepositoryID)) {
			return st, nil, errors.New("BACKUP_RESULT_INVALID")
		}
		ids[job.ID] = true
	}
	for _, job := range st.Restores {
		if !backupTaskID.MatchString(job.ID) || ids[job.ID] || !ids[job.BackupID] || !validPhase(job.State) || !appvolume.ValidBinding(job.Destination) {
			return st, nil, errors.New("RESTORE_RECORD_INVALID")
		}
		if job.State == "succeeded" && (job.Proof == nil || job.Proof.Method != "independent-readback-blake3-256") {
			return st, nil, errors.New("RESTORE_VERIFICATION_INVALID")
		}
		ids[job.ID] = true
	}
	return st, raw, nil
}
func (b *Backups) update(run func(*BackupState) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, raw, e := b.load()
	if e != nil {
		return e
	}
	if e = run(&st); e != nil {
		return e
	}
	if len(st.Jobs) > 128 || len(st.Restores) > 128 {
		return errors.New("BACKUP_RECORD_LIMIT")
	}
	_, e = b.store.Save(st, raw)
	return e
}
func (b *Backups) Status(ctx context.Context) (BackupStatus, error) {
	b.mu.Lock()
	st, _, e := b.load()
	b.mu.Unlock()
	if e != nil {
		return BackupStatus{}, e
	}
	for i := range st.Jobs {
		if st.Jobs[i].State == "preparing" || st.Jobs[i].State == "running" {
			task, e := b.tasks.Get(st.Jobs[i].ID)
			if e == nil && task.State != "queued" && task.State != "running" {
				st.Jobs[i].State = task.State
				st.Jobs[i].Error = task.Error
			}
		}
	}
	for i := range st.Restores {
		if st.Restores[i].State == "running" {
			task, e := b.tasks.Get(st.Restores[i].ID)
			if e == nil && task.State != "queued" && task.State != "running" {
				st.Restores[i].State = task.State
				st.Restores[i].Error = task.Error
			}
		}
	}
	status := BackupStatus{State: st, Coverage: backupCoverage}
	e = b.engine.Capabilities(ctx)
	status.Available = e == nil
	if e != nil {
		status.Reason = e.Error()
	}
	return status, nil
}
func directoryEmpty(file *os.File) error {
	names, e := file.Readdirnames(1)
	if e != io.EOF || len(names) > 0 {
		return errors.New("BACKUP_DIRECTORY_NOT_EMPTY: 请另选空目录，不会覆盖已有内容")
	}
	return nil
}
func overlap(a, b string) bool { return appmount.Within(a, b) || appmount.Within(b, a) }
func (b *Backups) compile(ctx context.Context, d BackupDraft, session string) (BackupParameters, error) {
	var p BackupParameters
	if d.Owner != "lighthost" && d.Owner != "system" {
		return p, errors.New("BACKUP_SOURCE_ADAPTER_UNAVAILABLE: 此所属模块的只读备份视图尚未接入")
	}
	if e := b.engine.Capabilities(ctx); e != nil {
		return p, e
	}
	sources, e := b.points.Sources(ctx, session)
	for _, s := range sources {
		if s.ID == d.SourceID && s.Owner == d.Owner {
			p.Source = s
			break
		}
	}
	if p.Source.ID == "" {
		if e != nil {
			return p, e
		}
		return p, errors.New("BACKUP_SOURCE_UNAVAILABLE")
	}
	if p.Source.Reason != "" {
		return p, errors.New(p.Source.Reason)
	}
	if reason := p.Source.BlockedActions["backup"]; reason != "" {
		return p, errors.New(reason)
	}
	if p.Source.Kind == "virtual_machine" {
		if e := guestfs.Ready(ctx); e != nil {
			return p, e
		}
		p.GuestPolicy = guestfs.Policy
	}
	if p.Source.Kind != "system_container" && p.Source.Kind != "system_ext4" && p.Source.Kind != "virtual_machine" {
		return p, errors.New("BACKUP_SOURCE_ADAPTER_UNAVAILABLE")
	}
	points, e := b.points.Points(ctx, session, p.Source)
	if e != nil {
		return p, e
	}
	for _, point := range points {
		if point.ID == d.PointID && point.SourceID == p.Source.ID && point.Owner == p.Source.Owner {
			p.Point = point
			break
		}
	}
	validScope := p.Point.Scope == "offline_ext4" || p.Point.Scope == "filesystem_ext4" || imagePointScope(p.Source, p.Point)
	if p.Point.State != "available" || p.Point.Reason != "" || !validScope {
		return p, errors.New("BACKUP_POINT_UNAVAILABLE: 恢复点的状态和覆盖范围需先核实")
	}
	if p.Source.Kind == "virtual_machine" {
		b.mu.Lock()
		st, _, err := b.load()
		b.mu.Unlock()
		if err != nil {
			return p, err
		}
		for _, job := range st.Jobs {
			if reason := guestUnsupported(job, p.Source, p.Point); reason != "" {
				return p, errors.New(reason)
			}
		}
	}
	if p.Roots, e = canonicalRoots(d.Roots); e != nil {
		return p, e
	}
	if p.Workspace, _, e = BindDirectory(ctx, b.reader, d.Workspace.ResourceID, d.Workspace.Path); e != nil {
		return p, e
	}
	if p.Repository, _, e = BindDirectory(ctx, b.reader, d.Repository.ResourceID, d.Repository.Path); e != nil {
		return p, e
	}
	if overlap(p.Repository.Path, p.Workspace.Path) {
		return p, errors.New("BACKUP_WORKSPACE_REPOSITORY_OVERLAP")
	}
	if p.Source.Owner == "system" {
		for _, binding := range []appvolume.Binding{p.Workspace, p.Repository} {
			for _, ancestor := range binding.Ancestry {
				if strings.HasPrefix(ancestor, p.Source.ResourceID+"|") {
					return p, errors.New("BACKUP_STORAGE_ON_SOURCE_VOLUME: 工作目录和备份仓库需位于被保护系统卷之外")
				}
			}
		}
	}
	repo, _, e := OpenDirectory(ctx, b.reader, p.Repository)
	if e != nil {
		return p, e
	}
	defer repo.Close()
	p.Initialize = d.Initialize
	if d.Initialize {
		if e = directoryEmpty(repo); e != nil {
			return p, e
		}
	} else {
		if p.RepositoryID, e = b.engine.Probe(ctx, repo, nil); e != nil {
			return p, e
		}
	}
	b.mu.Lock()
	st, _, e := b.load()
	b.mu.Unlock()
	if e != nil {
		return p, e
	}
	if len(st.Jobs) >= 128 {
		return p, errors.New("BACKUP_RECORD_LIMIT: 保留现有记录，请先处理归档")
	}
	return p, nil
}

type BackupPreview struct {
	Plan         execution.Plan   `json:"plan"`
	Parameters   BackupParameters `json:"parameters"`
	Confirmation string           `json:"confirmation"`
	Impact       string           `json:"impact"`
	Coverage     string           `json:"coverage"`
}

func (b *Backups) Preview(ctx context.Context, d BackupDraft, allowed bool, session string) (BackupPreview, error) {
	if !allowed {
		return BackupPreview{}, errors.New("PERMISSION_DENIED")
	}
	p, e := b.compile(ctx, d, session)
	if e != nil {
		return BackupPreview{}, e
	}
	raw, _ := json.Marshal(p)
	plan, e := b.tasks.Preflight(ctx, writeguard.Request{Action: "backup-create", Targets: backupTargets(writeguard.Target{ID: p.Source.ResourceID, Mode: "maintain"}, writeguard.Target{ID: p.Workspace.ResourceID, Mode: "use"}, writeguard.Target{ID: p.Repository.ResourceID, Mode: "use"}), Parameters: raw}, true)
	return BackupPreview{Plan: plan, Parameters: p, Confirmation: "确认备份所选目录", Impact: "从已存在的恢复点建立临时只读视图，备份所选目录并检查仓库。失败保留原数据和恢复点，临时视图按租约回收。新仓库按此设备当前目录创建，不代表异地或其他硬盘已有副本。", Coverage: backupCoverage}, e
}

// Distinct pinned directories can share a filesystem. The signed parameters
// retain each directory proof; admission takes one lock target per resource.
func backupTargets(targets ...writeguard.Target) []writeguard.Target {
	out := []writeguard.Target{}
	for _, target := range targets {
		index := -1
		for i, actual := range out {
			if actual.ID == target.ID {
				index = i
				break
			}
		}
		if index < 0 {
			out = append(out, target)
		} else if target.Mode == "maintain" {
			out[index] = target
		}
	}
	return out
}
func (b *Backups) views(p BackupParameters) *Views {
	return &Views{Root: filepath.Join(p.Workspace.Path, ".quickstart-recovery-views"), Driver: OwnedViews{Reader: b.reader, Workspace: p.Workspace}}
}
func (b *Backups) saveJob(job BackupJob) error {
	return b.update(func(st *BackupState) error {
		for i := range st.Jobs {
			if st.Jobs[i].ID == job.ID {
				st.Jobs[i] = job
				return nil
			}
		}
		st.Jobs = append(st.Jobs, job)
		return nil
	})
}
func (b *Backups) Apply(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool, session string) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	var p BackupParameters
	if plan.Request.Action != "backup-create" || json.Unmarshal(plan.Request.Parameters, &p) != nil {
		return execution.Task{}, errors.New("BACKUP_PLAN_INVALID")
	}
	if !acknowledged || confirmation != "确认备份所选目录" {
		return execution.Task{}, errors.New("BACKUP_CONFIRMATION_REQUIRED")
	}
	var job BackupJob
	step := execution.Step{Name: "建立只读租约、备份目录并检查仓库", Run: func(ctx context.Context) (resultError error) {
		d := BackupDraft{Owner: p.Source.Owner, SourceID: p.Source.ID, PointID: p.Point.ID, Workspace: DirectoryDraft{p.Workspace.ResourceID, p.Workspace.Path}, Repository: DirectoryDraft{p.Repository.ResourceID, p.Repository.Path}, Roots: p.Roots, Initialize: p.Initialize}
		fresh, e := b.compile(ctx, d, session)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(fresh, p) {
			return errors.New("BACKUP_SCOPE_CHANGED")
		}
		job = BackupJob{ID: lease.TaskID(ctx), Parameters: p, State: "preparing", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
		if e = b.saveJob(job); e != nil {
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
			resultError = errors.Join(resultError, b.saveJob(job))
		}()
		var view *ViewLease
		e = lease.Run(worker, "建立已登记的稳定只读源视图", func() error { var e error; view, e = b.views(p).Acquire(worker, p.Source, p.Point); return e })
		if e != nil {
			return e
		}
		defer func() {
			cleanup, finish := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer finish()
			resultError = errors.Join(resultError, view.Close(cleanup))
		}()
		statePath := filepath.Join(view.Path, "engine-state")
		if e = os.Mkdir(statePath, 0700); e != nil {
			return e
		}
		state, e := os.Open(statePath)
		if e != nil {
			return e
		}
		defer state.Close()
		repo, _, e := OpenDirectory(worker, b.reader, p.Repository)
		if e != nil {
			return e
		}
		defer repo.Close()
		if p.Initialize {
			if e = directoryEmpty(repo); e != nil {
				return e
			}
			e = lease.Run(worker, "初始化已确认的空备份仓库", func() error {
				var e error
				job.Parameters.RepositoryID, e = b.engine.Init(worker, repo, state, "qs-"+job.ID[:32])
				return e
			})
			if e != nil {
				return e
			}
		} else {
			id, e := b.engine.Probe(worker, repo, state)
			if e != nil {
				return e
			}
			if id != p.RepositoryID {
				return errors.New("BACKUP_REPOSITORY_IDENTITY_CHANGED")
			}
		}
		job.State = "running"
		if e = b.saveJob(job); e != nil {
			return e
		}
		e = lease.Run(worker, "从只读视图备份目录并校验仓库数据", func() error {
			var e error
			job.Result, e = b.engine.Backup(worker, repo, state, view, p.Roots, "qs-"+job.ID[:32])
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
func (b *Backups) Cancel(id string, allowed bool) error {
	if !allowed {
		return errors.New("PERMISSION_DENIED")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	cancel, ok := b.active[id]
	if !ok {
		return errors.New("BACKUP_NOT_ACTIVE: 请查询原任务，已结束或中断的任务不会重放")
	}
	cancel()
	return nil
}

// No task is replayed after restart. Only expired, unlocked, owned views are
// reclaimed, and the original workspace UUID is checked on every attempt.
func (b *Backups) Collect(ctx context.Context) error {
	return b.tasks.WithHostLease(ctx, func(ctx context.Context) error {
		if e := (SystemPoints{Reader: b.reader, Ownership: ownership.Store{Path: ownership.Path}}).ThawOrphans(ctx); e != nil {
			return e
		}
		b.mu.Lock()
		st, _, e := b.load()
		b.mu.Unlock()
		if e != nil {
			return e
		}
		seen := map[string]bool{}
		var failures []error
		for _, job := range st.Jobs {
			// A successful job is persisted only after finally-release completes.
			// Re-probing every already-clean workspace under the host lock would
			// unnecessarily block new plans once per minute.
			if job.State == "succeeded" {
				continue
			}
			key := job.Parameters.Workspace.UUID + "|" + job.Parameters.Workspace.Path
			if seen[key] {
				continue
			}
			seen[key] = true
			if _, e = b.views(job.Parameters).Collect(ctx, time.Now().UTC()); e != nil {
				failures = append(failures, e)
			}
		}
		for _, restore := range st.Restores {
			if restore.State == "succeeded" {
				continue
			}
			for _, job := range st.Jobs {
				if job.ID == restore.BackupID {
					if e = b.removeRestoreWorkspace(ctx, job.Parameters.Workspace, ".quickstart-restore-"+restore.ID); e != nil {
						failures = append(failures, e)
					}
					break
				}
			}
		}
		return errors.Join(failures...)
	})
}
func (b *Backups) Run(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		_ = b.Collect(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
