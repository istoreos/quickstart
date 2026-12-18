package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Source struct {
	Owner          string            `json:"owner"`
	ID             string            `json:"id"`
	ResourceID     string            `json:"resourceId"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	Generation     int               `json:"generation"`
	Consistency    string            `json:"consistency"`
	Coverage       []string          `json:"coverage"`
	Exclusions     []string          `json:"exclusions"`
	Reason         string            `json:"reason,omitempty"`
	BlockedActions map[string]string `json:"blockedActions,omitempty"`
}
type Point struct {
	ID               string      `json:"id"`
	SourceID         string      `json:"sourceId"`
	Owner            string      `json:"owner"`
	Name             string      `json:"name"`
	State            string      `json:"state"`
	Consistency      string      `json:"consistency"`
	Scope            string      `json:"scope"`
	CreatedAt        string      `json:"createdAt"`
	Reason           string      `json:"reason,omitempty"`
	Space            *PointSpace `json:"space,omitempty"`
	ManagedDiskCount *int        `json:"managedDiskCount,omitempty"`
}
type PointSpace struct {
	Before map[string]string `json:"before"`
	After  map[string]string `json:"after,omitempty"`
	State  string            `json:"state"`
}
type Draft struct {
	Owner    string `json:"owner"`
	SourceID string `json:"sourceId"`
	Action   string `json:"action"`
	PointID  string `json:"pointId,omitempty"`
	Name     string `json:"name,omitempty"`
}
type PointProvider interface {
	Sources(context.Context, string) ([]Source, error)
	Points(context.Context, string, Source) ([]Point, error)
	ExecutePoint(context.Context, string, string, Source, Draft, func(string) error) (any, error)
}
type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Service struct {
	reader           Reader
	tasks            *execution.Manager
	provider         PointProvider
	cache            *statefile.Store
	statusMu         sync.Mutex
	rootOwner        func() (ownership.SandboxRoot, error)
	stoppedRootOwner func(context.Context, Draft) (stoppedPointBinding, error)
	afterPoint       func()
}

func New(r Reader, m *execution.Manager, p PointProvider) *Service {
	return &Service{reader: r, tasks: m, provider: p}
}

const PointCachePath = "/etc/quickstart/storage/recovery-status.json"

func (s *Service) WithCache(path string) *Service {
	s.cache = &statefile.Store{Path: path, Limit: 2 * 1024 * 1024}
	return s
}

type Status struct {
	Sources   []Source `json:"sources"`
	Points    []Point  `json:"points"`
	Partial   bool     `json:"partial"`
	Reason    string   `json:"reason,omitempty"`
	Retention string   `json:"retention"`
}

const retention = "手动保留，按所属模块限制；不会自动删除旧恢复点。快照仍依赖原存储，不能代替独立备份。"

func (s *Service) Status(ctx context.Context, session string) Status {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	v := Status{Sources: []Source{}, Points: []Point{}, Retention: retention}
	sources, e := s.provider.Sources(ctx, session)
	if e != nil {
		v.Partial = true
		v.Reason = e.Error()
	}
	for _, source := range sources {
		points, e := s.provider.Points(ctx, session, source)
		if e != nil {
			v.Partial = true
			v.Reason = e.Error()
			if source.Reason == "" {
				source.Reason = "RECOVERY_POINTS_UNKNOWN: 所属模块恢复点读取失败，保留已有记录"
			}
		}
		v.Sources = append(v.Sources, source)
		v.Points = append(v.Points, points...)
	}
	return s.retainStatus(v)
}

type pointParameters struct {
	RootExitTaskID    string                    `json:"rootExitTaskId,omitempty"`
	RootRestoreTaskID string                    `json:"rootRestoreTaskId,omitempty"`
	RootSnapshotUUID  string                    `json:"rootSnapshotUuid,omitempty"`
	RootBase          *sandboxboot.BaseIdentity `json:"rootBase,omitempty"`
	RootTaskID        string                    `json:"rootTaskId,omitempty"`
	RootBootID        string                    `json:"rootBootId,omitempty"`
	Draft             Draft                     `json:"draft"`
	Source            Source                    `json:"source"`
	Point             *Point                    `json:"point,omitempty"`
}
type Preview struct {
	Plan         execution.Plan `json:"plan"`
	Source       Source         `json:"source"`
	Point        *Point         `json:"point,omitempty"`
	Confirmation string         `json:"confirmation"`
	Impact       string         `json:"impact"`
	Retention    string         `json:"retention"`
}

func pointImpact(action string) string {
	switch action {
	case "create":
		return "所属模块创建恢复点；主机按所属模块规则停止后恢复运行。仅覆盖所列范围，不承诺数据库静默或外部卷一致性。"
	case "restore":
		return "停止应用并用此恢复点替换所列范围内的当前数据和配置；此后的修改会丢失。失败不承诺自动回滚，请先完成独立备份。"
	case "clone":
		return "所属模块从恢复点创建独立主机，容量和网络由所属模块核对；不会替换原主机。"
	case "delete":
		return "删除此恢复点，不能撤销；实际回收空间取决于仍被引用的数据块，需重新采样。"
	case "inspect":
		return "核对原任务登记与现有恢复点身份，不重做创建、恢复或删除命令。"
	}
	return ""
}
func pointConfirmation(action string) string {
	return map[string]string{"create": "确认创建恢复点", "restore": "确认使用恢复点", "clone": "确认克隆主机", "delete": "确认删除恢复点", "inspect": "确认核对原恢复点"}[action]
}
func (s *Service) compile(ctx context.Context, session string, d Draft) (pointParameters, error) {
	p := pointParameters{Draft: d}
	limit := 80
	if s.rootOwner != nil {
		limit = 48
		if d.Owner != "system" || d.Action != "create" && d.Action != "inspect" && d.Action != "delete" {
			return p, errors.New("ROOT_RECOVERY_ACTION_UNVERIFIED")
		}
	}
	if pointImpact(d.Action) == "" || (d.Owner != "lighthost" && d.Owner != "system") || !utf8.ValidString(d.Name) || utf8.RuneCountInString(d.Name) > limit || strings.ContainsAny(d.Name, "\x00\r\n") {
		return p, errors.New("RECOVERY_REQUEST_INVALID")
	}
	if s.rootOwner != nil && d.Action == "create" {
		p.Draft.Name = strings.TrimSpace(d.Name)
		if p.Draft.Name == "" {
			p.Draft.Name = "系统改动恢复点"
		}
	}
	if s.rootOwner == nil && (d.Action == "create" || d.Action == "clone") && strings.TrimSpace(d.Name) == "" {
		return p, errors.New("RECOVERY_NAME_REQUIRED")
	}
	if d.Action == "create" && d.PointID != "" || d.Action != "create" && d.PointID == "" {
		return p, errors.New("RECOVERY_POINT_REQUIRED")
	}
	sources, e := s.provider.Sources(ctx, session)
	for _, v := range sources {
		if v.Owner == d.Owner && v.ID == d.SourceID {
			p.Source = v
			break
		}
	}
	if p.Source.ID == "" {
		if e != nil {
			return p, e
		}
		return p, errors.New("RECOVERY_SOURCE_UNAVAILABLE")
	}
	if p.Source.Reason != "" {
		return p, errors.New(p.Source.Reason)
	}
	if s.rootOwner != nil {
		root, err := s.rootOwner()
		if err != nil && s.stoppedRootOwner != nil && (d.Action == "delete" || d.Action == "inspect") {
			stopped, stoppedError := s.stoppedRootOwner(ctx, d)
			if stoppedError != nil {
				return p, stoppedError
			}
			root, err = stopped.Root, nil
			p.RootExitTaskID, p.RootSnapshotUUID = stopped.ExitTaskID, stopped.SnapshotUUID
		}
		if err != nil {
			return p, err
		}
		if p.Source.Owner != "system" || p.Source.Kind != "root_overlay" || p.Source.ID != root.Volume.ID || p.Source.ResourceID != "lv:"+root.Volume.UUID || len(root.TaskID) != 64 {
			return p, errors.New("ROOT_RECOVERY_PLAN_OWNER_CHANGED")
		}
		p.RootTaskID = root.TaskID
		p.RootBootID = root.ObservedBootID
		if p.RootExitTaskID != "" {
			p.RootBootID = bootID()
		}
	} else if p.Source.Kind == "root_overlay" {
		return p, errors.New("ROOT_RECOVERY_OWNER_REQUIRED")
	}
	if reason := p.Source.BlockedActions[d.Action]; reason != "" {
		return p, errors.New(reason)
	}
	points, e := s.provider.Points(ctx, session, p.Source)
	if e != nil {
		return p, e
	}
	if d.Action == "create" {
		retained := 0
		for _, point := range points {
			if point.State != "used" && point.State != "deleted" && point.State != "failed" {
				retained++
			}
		}
		if retained >= 32 {
			return p, errors.New("RECOVERY_POINT_LIMIT: 请先在所属模块核对和删除不再需要的恢复点")
		}
		return p, nil
	}
	for _, v := range points {
		if v.ID == d.PointID && v.SourceID == d.SourceID && v.Owner == d.Owner {
			point := v
			p.Point = &point
			break
		}
	}
	if p.Point == nil {
		return p, errors.New("RECOVERY_POINT_NOT_FOUND")
	}
	rootHistoricalDelete := s.rootOwner != nil && d.Action == "delete" && p.Point.State == "unknown" && (strings.HasPrefix(p.Point.Reason, "ROOT_RECOVERY_BASE_CHANGED:") || strings.HasPrefix(p.Point.Reason, "ROOT_RECOVERY_RUNTIME_UNVERIFIED:"))
	rootHistoricalDelete = rootHistoricalDelete || p.RootExitTaskID != "" && d.Action == "delete" && p.Point.State == "unknown" && strings.HasPrefix(p.Point.Reason, rootStoppedRetained)
	if s.rootOwner != nil && d.Action == "delete" && strings.HasPrefix(p.Point.Reason, "ROOT_DELETE_RESULT_UNKNOWN:") {
		return p, errors.New(p.Point.Reason)
	}
	if p.Point.State != "available" && !rootHistoricalDelete && !(d.Owner == "system" && (d.Action == "inspect" && (p.Point.State == "unverified" || p.Point.State == "failed" || p.Point.State == "unknown" && p.Point.Reason == pendingPointReason) || d.Action == "delete" && (p.Point.State == "unverified" || p.Point.State == "failed"))) {
		return p, errors.New("RECOVERY_POINT_UNAVAILABLE: 请在所属模块核对原操作")
	}
	if p.Point.Reason != "" && d.Action != "inspect" && !rootHistoricalDelete && !(d.Owner == "system" && d.Action == "delete" && (p.Point.State == "unverified" || p.Point.State == "failed")) {
		return p, errors.New(p.Point.Reason)
	}
	if p.Point.Scope != "legacy_root_config" && p.Point.Scope != "offline_ext4" && p.Point.Scope != "filesystem_ext4" && !(s.rootOwner != nil && p.Point.Scope == "root_overlay") {
		return p, errors.New("RECOVERY_SCOPE_UNSUPPORTED: 覆盖范围尚未接入，不能按根卷恢复点操作")
	}
	return p, nil
}
func (s *Service) Preview(ctx context.Context, d Draft, allowed bool, session string) (Preview, error) {
	if !allowed {
		return Preview{}, errors.New("PERMISSION_DENIED")
	}
	if s.rootOwner != nil && !lease.Held(ctx) {
		var preview Preview
		err := s.tasks.WithHostLease(ctx, func(ctx context.Context) error {
			var err error
			preview, err = s.Preview(ctx, d, allowed, session)
			return err
		})
		return preview, err
	}
	p, e := s.compile(ctx, session, d)
	if e != nil {
		return Preview{}, e
	}
	raw, _ := json.Marshal(p)
	plan, e := s.tasks.Preflight(ctx, writeguard.Request{Action: "recovery-" + d.Action, Targets: []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin"}, Parameters: raw}, allowed)
	impact := pointImpact(d.Action)
	if s.rootOwner != nil && d.Action == "create" {
		impact = "保存当前系统沙箱根可写层；不包含基础区或独立挂载数据，同池恢复点不能替代独立备份。"
	}
	if d.Owner == "system" && d.Action == "restore" {
		impact = "在卷已离线、无消费者后合并恢复点，替换卷内当前数据。此恢复点会被消耗；恢复完成后按需新建。失败保留实际状态，不承诺自动回滚。"
	}
	return Preview{Plan: plan, Source: p.Source, Point: p.Point, Confirmation: pointConfirmation(d.Action), Impact: impact, Retention: retention}, e
}
func (s *Service) Apply(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool, session string) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	var p pointParameters
	if json.Unmarshal(plan.Request.Parameters, &p) != nil || plan.Request.Action != "recovery-"+p.Draft.Action || pointImpact(p.Draft.Action) == "" {
		return execution.Task{}, errors.New("RECOVERY_PLAN_INVALID")
	}
	if (s.rootOwner != nil) != (p.RootTaskID != "") {
		return execution.Task{}, errors.New("RECOVERY_PLAN_SCOPE_INVALID")
	}
	if !acknowledged || confirmation != pointConfirmation(p.Draft.Action) {
		return execution.Task{}, errors.New("RECOVERY_CONFIRMATION_REQUIRED")
	}
	var result any
	step := execution.Step{Name: "由所属模块执行并核对恢复点结果", Run: func(ctx context.Context) error {
		if s.afterPoint != nil {
			defer s.afterPoint()
		}
		fresh, e := s.compile(ctx, session, p.Draft)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(fresh, p) {
			return errors.New("RECOVERY_OWNER_CHANGED: 所属模块状态已变化，请重新核对")
		}
		result, e = s.provider.ExecutePoint(ctx, session, "qs-point-"+lease.TaskID(ctx), p.Source, p.Draft, func(id string) error {
			// The owner reference is journalled before polling; interruption is
			// resolved by inspecting this same operation, never resubmitting it.
			return lease.Run(ctx, "所属模块操作已接收："+id, func() error { return nil })
		})
		return e
	}, Response: func() json.RawMessage { raw, _ := json.Marshal(result); return raw }}
	return s.tasks.Submit(ctx, plan, key, allowed, []execution.Step{step})
}
