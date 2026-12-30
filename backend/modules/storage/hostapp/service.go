package hostapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"os"
	"strconv"
)

var steps = []string{"登记并核对本次LightHost交接", "核对管理文件实际UUID挂载及容量", "配置专属存储归属", "核对后通过原生服务启动所有者", "由LightHost验证初始化并核对实际存储"}

func request(p Parameters) writeguard.Request {
	raw, _ := json.Marshal(p)
	targets := []writeguard.Target{{ID: p.Management.ResourceID, Mode: "use"}}
	if p.Source != nil {
		targets = append(targets, writeguard.Target{ID: p.Source.Resource.ID, Mode: sourceMode(p)})
	}
	return writeguard.Request{Action: "lighthost-handoff", Targets: targets, Parameters: raw}
}
func sourceMode(p Parameters) string {
	if p.Kind == "resume" {
		return "maintain"
	}
	return "erase"
}
func enough(available *string) error {
	if available == nil {
		return errors.New("LIGHTHOST_CAPACITY_UNKNOWN: 先挂载并核实目标实际可用空间")
	}
	n, e := strconv.ParseUint(*available, 10, 64)
	if e != nil || n < MinimumAvailableBytes {
		return errors.New("LIGHTHOST_SPACE_INSUFFICIENT: 管理文件目标至少需要768 MiB实际可用空间")
	}
	return nil
}
func (s *Service) Preflight(ctx context.Context, d Draft, allowed bool) (Preview, error) {
	var out Preview
	var p Parameters
	var available *string
	attempt := make([]byte, 16)
	if _, e := rand.Read(attempt); e != nil {
		return out, e
	}
	attemptKey := hex.EncodeToString(attempt)
	plan, err := s.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		old, raw, e := s.store.Load()
		if e != nil {
			return writeguard.Request{}, e
		}
		p = Parameters{OwnerKey: attemptKey, Kind: d.Kind, PreviousDigest: digest(raw), ReturnTo: "/storage?tab=pools"}

		cfg, e := s.provider.Configuration(ctx)
		if e != nil {
			return writeguard.Request{}, e
		}
		if len(raw) > 0 {
			if e = checkConfiguration(old, cfg); e != nil {
				return writeguard.Request{}, e
			}
		}
		p.ConfigDigest = cfg
		if d.Kind == "resume" {
			if len(raw) == 0 || old.Phase == "active" {
				return writeguard.Request{}, errors.New("LIGHTHOST_NO_INTERRUPTED_HANDOFF")
			}
			p = old.Intent
			p.Kind = "resume"
			p.PreviousDigest = digest(raw)
			p.Management = old.Management
			if old.OwnerKey != "" && old.OwnerStatus != "failed" && old.OwnerStatus != "cancelled" {
				p.OwnerKey = old.OwnerKey
			} else {
				p.OwnerKey = attemptKey
			}
		} else if d.Kind == "management" {
			if len(raw) > 0 {
				return writeguard.Request{}, errors.New("LIGHTHOST_ALREADY_REGISTERED: 已有管理目录请从所有者维护，不隐式迁移")
			}
			r, ok := snapshot.Resource(d.ResourceID)
			if !ok {
				return writeguard.Request{}, errors.New("LIGHTHOST_TARGET_MISSING")
			}
			p.Management, e = managementBinding(snapshot, r, d.Path, d.MountPoint)
			if e != nil {
				return writeguard.Request{}, e
			}
		} else if d.Kind == "create-pool" {
			if len(raw) == 0 || old.Phase != "active" || old.Pool != nil {
				return writeguard.Request{}, errors.New("LIGHTHOST_MANAGEMENT_NOT_READY: 先完成管理目录接收；后续池维护由所有者执行")
			}
			p.Management = old.Management
			r, ok := snapshot.Resource(d.ResourceID)
			if !ok || (r.Kind != "disk" && r.Kind != "partition") || r.Filesystem != "" || r.Details["pvUUID"] != "" {
				return writeguard.Request{}, errors.New("LIGHTHOST_EMPTY_SOURCE_REQUIRED")
			}
			proof, e := s.provider.Source(ctx, snapshot, r)
			if e != nil {
				return writeguard.Request{}, e
			}
			p.Source = &proof
			p.PoolName = "qs_host_" + digest([]byte(r.Identity.Key))[:16]
		} else {
			return writeguard.Request{}, errors.New("LIGHTHOST_KIND_INVALID")
		}
		if p.Source != nil {
			r, ok := snapshot.Resource(p.Source.Resource.ID)
			if !ok || !sameGeometry(r, p.Source.Resource) {
				return writeguard.Request{}, errors.New("LIGHTHOST_APPROVED_SOURCE_CHANGED")
			}
			if r.Details["pvUUID"] == "" {
				if e = CheckSource(snapshot, *p.Source); e != nil {
					return writeguard.Request{}, e
				}
			}
		}
		if e = appvolume.CheckProof(snapshot, p.Management, true, "lighthost-management"); e != nil {
			return writeguard.Request{}, e
		}
		p.RuntimeDigest, e = s.provider.Prerequisites(ctx, p.Management)
		if e != nil {
			return writeguard.Request{}, e
		}
		available, e = s.provider.Check(ctx, p.Management)
		if e != nil {
			return writeguard.Request{}, e
		}
		if e = enough(available); e != nil {
			return writeguard.Request{}, e
		}
		return request(p), nil
	})
	if err != nil {
		return out, err
	}
	return Preview{Plan: plan, Management: p.Management, MinimumAvailableBytes: MinimumAvailableBytes, AvailableBytes: available, Confirmation: confirmation(p), Steps: steps, ReturnTo: p.ReturnTo}, nil
}
func confirmation(p Parameters) string {
	if p.Source != nil {
		return p.Source.Resource.Name
	}
	return p.Management.Path
}
func (s *Service) Apply(ctx context.Context, plan execution.Plan, key, confirm string, ack, allowed bool, session string) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	if old, e := s.tasks.LookupKey(key); e == nil {
		if old.Plan.Request.Action != "lighthost-handoff" {
			return execution.Task{}, errors.New("IDEMPOTENCY_CONFLICT")
		}
		return s.tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "原任务", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(e) {
		return execution.Task{}, e
	}
	var p Parameters
	if plan.Request.Action != "lighthost-handoff" || json.Unmarshal(plan.Request.Parameters, &p) != nil || !appvolume.ValidBinding(p.Management) || p.ReturnTo != "/storage?tab=pools" || !ack || confirmation(p) != confirm {
		return execution.Task{}, errors.New("LIGHTHOST_CONFIRMATION_INVALID")
	}
	return s.tasks.Submit(ctx, plan, key, allowed, s.workflow(p, session))
}
func (s *Service) Status(ctx context.Context, session string) Status {
	installationError := s.provider.Installation(ctx)
	out := Status{OwnerURL: "/apps/lighthost/", ReturnTo: "/storage?tab=pools"}
	st, raw, e := s.store.Load()
	if e != nil {
		out.Reason = e.Error()
		return out
	}
	if len(raw) == 0 {
		out.CanPlan = installationError == nil
		out.Reason = "尚未交接；请选择 Quickstart 应用池管理卷，LightHost 将在交接任务中准备运行时"
		if installationError != nil {
			out.Reason = installationError.Error()
		}
		return out
	}
	out.State = &st
	cfg, e := s.provider.Configuration(ctx)
	if e != nil {
		out.Reason = e.Error()
		return out
	}
	if e = checkConfiguration(st, cfg); e != nil {
		out.Reason = e.Error()
		return out
	}
	if e = s.provider.CheckRegisteredConfig(ctx, st); e != nil {
		out.Reason = e.Error()
		return out
	}
	out.CanPlan = installationError == nil && (st.Phase != "active" || st.Pool == nil)
	_, e = s.provider.Check(ctx, st.Management)
	if e == nil && st.Pool != nil {
		e = s.provider.CheckPool(ctx, *st.Pool)
	}
	if e == nil && st.Phase == "active" {
		out.Ready, e = s.provider.OwnerReady(ctx, st, session)
	}
	if e != nil {
		out.Reason = e.Error()
	} else if st.Phase != "active" {
		out.Reason = "交接尚未完成；核对原任务后显式继续"
	}
	if installationError != nil {
		out.Ready = false
		if out.Reason == "" {
			out.Reason = installationError.Error()
		}
	}
	return out
}
func (s *Service) workflow(p Parameters, session string) []execution.Step {
	var st State
	var raw []byte
	save := func(phase string) error {
		st.Intent = p
		if st.OwnerKey != p.OwnerKey {
			st.OwnerKey = p.OwnerKey
			st.OperationID = ""
			st.OwnerStatus = ""
		}
		st.Phase = phase
		var e error
		raw, e = s.store.Save(st, raw)
		return e
	}
	flow := []execution.Step{
		{Name: steps[0], Run: func(ctx context.Context) error {
			var e error
			st, raw, e = s.store.Load()
			if e != nil {
				return e
			}
			if digest(raw) != p.PreviousDigest {
				return errors.New("LIGHTHOST_STATE_CHANGED")
			}
			if e = appvolume.CheckProof(s.reader.Snapshot(ctx, true), p.Management, true, "lighthost-management"); e != nil {
				return e
			}
			actual, e := s.provider.Prerequisites(ctx, p.Management)
			if e != nil {
				return e
			}
			if actual != p.RuntimeDigest {
				return errors.New("LIGHTHOST_RUNTIME_CHANGED")
			}
			cfg, e := s.provider.Configuration(ctx)
			if e != nil {
				return e
			}
			if p.Kind == "management" {
				if p.ConfigDigest == "" || cfg != p.ConfigDigest {
					return registrationChanged()
				}
				st = State{Version: 1, Management: p.Management, ConfigDigest: cfg}
			} else if e = checkConfiguration(st, cfg); e != nil {
				return e
			}
			return save("preparing")
		}},
		{Name: steps[1], Run: func(ctx context.Context) error {
			b, e := s.provider.Prepare(ctx, st.Management)
			if e != nil {
				return e
			}
			st.Management = b
			available, e := s.provider.Check(ctx, b)
			if e != nil {
				return e
			}
			if e = enough(available); e != nil {
				return e
			}
			return save("preparing")
		}},
		{Name: steps[2], Run: func(ctx context.Context) error {
			if p.Source != nil {
				pool, e := s.provider.CreatePool(ctx, *p.Source, p.PoolName)
				if e != nil {
					return e
				}
				st.Pool = &pool
				if e = save("preparing"); e != nil {
					return e
				}
			}
			cfg, e := s.provider.Configure(ctx, st)
			if e != nil {
				return e
			}
			st.ConfigDigest = cfg
			return save("configured")
		}},
		{Name: steps[3], Run: func(ctx context.Context) error {
			if e := save("starting"); e != nil {
				return e
			}
			return s.provider.Start(ctx, st)
		}},
		{Name: steps[4], Verify: true, Run: func(ctx context.Context) error {
			if st.Pool != nil {
				if e := s.provider.CheckPool(ctx, *st.Pool); e != nil {
					return e
				}
			}
			op, e := s.provider.Verify(ctx, st, session, func(id, status string) error { st.OperationID = id; st.OwnerStatus = status; return save(st.Phase) })
			if e != nil {
				return e
			}
			st.OperationID = op
			return save("active")
		}},
	}
	for i := 1; i < len(flow); i++ {
		run := flow[i].Run
		flow[i].Run = func(ctx context.Context) error {
			cfg, e := s.provider.Configuration(ctx)
			if e != nil {
				return e
			}
			if e = checkConfiguration(st, cfg); e != nil {
				return e
			}
			return run(ctx)
		}
	}
	return flow
}
