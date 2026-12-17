package hostapp

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func (s *Service) Ready(ctx context.Context) error {
	st, raw, e := s.store.Load()
	if e != nil {
		return e
	}
	if len(raw) == 0 || st.Phase != "active" || st.Pool != nil {
		return errors.New("LIGHTHOST_RECEIVER_NOT_READY: 先完成管理目录接收；已有主机池后从LightHost管理")
	}
	cfg, e := s.provider.Configuration(ctx)
	if e != nil {
		return e
	}
	if e = checkConfiguration(st, cfg); e != nil {
		return e
	}
	if _, e = s.provider.Prerequisites(ctx, st.Management); e != nil {
		return e
	}
	available, e := s.provider.Check(ctx, st.Management)
	if e != nil {
		return e
	}
	return enough(available)
}

// LayoutStep composes within the existing signed layout and host lease. It
// never submits a nested task or modifies Incus internal logical volumes.
func (s *Service) LayoutStep(ctx context.Context, snap inventory.Snapshot, id, name, session string) (execution.Step, error) {
	if e := s.Ready(ctx); e != nil {
		return execution.Step{}, e
	}
	r, ok := snap.Resource(id)
	if !ok || (r.Kind != "disk" && r.Kind != "partition") || r.Filesystem != "" || r.Details["pvUUID"] != "" || !poolName.MatchString(name) {
		return execution.Step{}, errors.New("LIGHTHOST_LAYOUT_SOURCE_INVALID")
	}

	proof, e := s.provider.Source(ctx, snap, r)
	if e != nil {
		return execution.Step{}, e
	}
	st, raw, e := s.store.Load()
	if e != nil {
		return execution.Step{}, e
	}
	runtime, e := s.provider.Prerequisites(ctx, st.Management)
	if e != nil {
		return execution.Step{}, e
	}
	p := Parameters{ConfigDigest: st.ConfigDigest, OwnerKey: st.OwnerKey, Kind: "create-pool", Management: st.Management, Source: &proof, PoolName: name, PreviousDigest: digest(raw), RuntimeDigest: runtime, ReturnTo: "/storage?tab=pools"}
	return execution.Step{Name: "将专属主机来源交给Incus创建独立VG/thin-pool", Run: func(ctx context.Context) error {
		for _, step := range s.workflow(p, session) {
			if e := step.Run(ctx); e != nil {
				return e
			}
		}
		return nil
	}}, nil
}
