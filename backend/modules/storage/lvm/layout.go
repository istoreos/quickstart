package lvm

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (m *Service) PlanCapacity(ctx context.Context, sourceBytes uint64) (CapacityPolicy, error) {
	estimated, err := m.provider.MetadataBytes(ctx, sourceBytes, chunkBytes, metadataMaxThins)
	if err != nil {
		return CapacityPolicy{}, err
	}
	return policy(sourceBytes, estimated)
}

// LayoutStep composes a fixed pool use case under an already-held outer lease.
// It does not submit or sign another task. The caller must first prove the
// materialized partition belongs to its original signed range.
func (m *Service) LayoutStep(ctx context.Context, s inventory.Snapshot, resourceID string, planned ownership.Pool, expected CapacityPolicy) (execution.Step, error) {
	req, _, err := m.compile(ctx, s, []Draft{{Kind: "create-system-pool", ResourceID: resourceID}}, true)
	if err != nil {
		return execution.Step{}, err
	}
	p, err := decode(execution.Plan{Request: req})
	if err != nil {
		return execution.Step{}, err
	}
	op := p.Operations[0]
	if op.Policy != expected || planned.State != "preparing" || planned.PVUUID != "" || planned.VGUUID != "" || planned.PoolUUID != "" {
		return execution.Step{}, errors.New("LAYOUT_POOL_PARAMETERS_CHANGED")
	}
	planned.Source = op.Pool.Source
	if err = validPool(planned); err != nil {
		return execution.Step{}, err
	}
	op.Pool = planned
	op.UsageRevision = s.UsageRevision
	return execution.Step{Name: "准备系统应用专属VG/thin-pool", Run: func(ctx context.Context) error { return m.createPool(ctx, op) }}, nil
}
