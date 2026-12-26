package lvm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// recoverPoolFacts is the only path that may reconstruct a missing registry.
// It does not adopt a VG from its name alone: all on-disk identities, the
// original Quickstart tag, live thin status and the empty four-LV layout must
// agree. Recovery writes metadata only; actual removal remains a second plan.
func recoverPoolFacts(s inventory.Snapshot, targetID string) (ownership.Pool, inventory.Resource, inventory.Resource, []LVFact, error) {
	bad := errors.New("LVM_RECOVERY_PROOF_INCOMPLETE: 仅可恢复可核实的空 Quickstart 应用池")
	if !fresh(s, "blocks") || !fresh(s, "lvm") {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	for _, fact := range s.Sources {
		if fact.ID == "root-recovery" && fact.ReadState != inventory.Fresh {
			return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
		}
	}
	pool, ok := s.Resource(targetID)
	if !ok || pool.Kind != "thin-pool" || pool.Name != "apps" || pool.ReadState != inventory.Fresh || pool.Protected || pool.ReadOnly || pool.Owner != "unknown" || pool.Identity.UUID == "" || pool.Details["segtype"] != "thin-pool" || pool.Details["thinStatusState"] != "fresh" || pool.Details["thinMode"] != "rw" || pool.Details["thinNeedsCheck"] != "-" || pool.Details["thinDataUsedBlocks"] != "0" || pool.Details["thinDataTotalBlocks"] == "" || len(pool.Mounts) != 0 {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	tag := pool.Details["lv_tags"]
	id := strings.TrimPrefix(tag, "quickstart.")
	if len(id) != 24 || tag != "quickstart."+id {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	if _, err := hex.DecodeString(id); err != nil {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	vgUUID := pool.Details["vgUUID"]
	vg, ok := s.Resource("vg:" + vgUUID)
	if !ok || vgUUID == "" || vg.Name != "qs_"+id || vg.Identity.UUID != vgUUID || vg.Owner != "unknown" || vg.ReadState != inventory.Fresh || vg.Protected || vg.ReadOnly || vg.Details["pvCount"] != "1" || !hasTag(vg.Details["vgTags"], tag) || len(vg.Parents) != 1 || len(vg.Mounts) != 0 || len(pool.Parents) != 1 || pool.Parents[0] != vg.ID {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	source, ok := s.Resource(vg.Parents[0])
	if !ok || source.Owner != "unknown" || source.Protected || source.ReadOnly || source.ReadState != inventory.Fresh || source.Filesystem != "LVM2_member" || source.Details["vgUUID"] != vgUUID || source.Details["pvUUID"] == "" || len(source.Mounts) != 0 {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	proof, err := QualifiedSource(s, source)
	if err != nil {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	for _, r := range []inventory.Resource{source, vg, pool} {
		for _, c := range r.Consumers {
			if !strings.HasPrefix(c.ID, "holder:") && !(r.ID == source.ID && c.ID == "signature") {
				return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
			}
		}
	}
	roles := map[string]bool{"private,thin,pool,data": false, "private,thin,pool,metadata": false, "private,pool,spare": false}
	count := 0
	for _, r := range s.Resources {
		if (r.Kind != "lv" && r.Kind != "thin-pool") || r.Details["vgUUID"] != vgUUID {
			continue
		}
		count++
		if r.ID == pool.ID {
			continue
		}
		role := r.Details["lv_role"]
		if _, ok := roles[role]; !ok || roles[role] || r.Kind != "lv" || r.Owner != "unknown" || r.Protected || r.ReadOnly || r.ReadState != inventory.Fresh || len(r.Mounts) != 0 || len(r.Parents) != 1 || r.Parents[0] != vg.ID {
			return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
		}
		for _, c := range r.Consumers {
			if !strings.HasPrefix(c.ID, "holder:") {
				return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
			}
		}
		roles[role] = true
	}
	if count != 4 || !roles["private,thin,pool,data"] || !roles["private,thin,pool,metadata"] || !roles["private,pool,spare"] {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	p := ownership.Pool{ID: id, Source: proof, Tag: tag, VGName: vg.Name, PoolName: pool.Name, PVUUID: source.Details["pvUUID"], VGUUID: vgUUID, PoolUUID: pool.Identity.UUID, State: "ready"}
	if err := (ownership.Registry{Version: 1, Pools: []ownership.Pool{p}, Volumes: []ownership.Volume{}}).Validate(); err != nil {
		return ownership.Pool{}, inventory.Resource{}, inventory.Resource{}, nil, bad
	}
	return p, source, pool, layout(s, vgUUID), nil
}

func (m *Service) compileRecoverPool(s inventory.Snapshot, draft Draft) (writeguard.Request, []string, error) {
	req := writeguard.Request{Action: "system-lvm"}
	if draft.Name != "" || draft.Purpose != "" || draft.Bytes != "" || draft.Initialization != "" || draft.MountPoint != "" || draft.AutoMount != nil {
		return req, nil, errors.New("LVM_OPERATION_FIELDS_INVALID")
	}
	registry, raw, err := m.store.Load()
	if err != nil {
		return req, nil, err
	}
	if raw != nil || len(registry.Pools) != 0 || len(registry.Volumes) != 0 {
		return req, nil, errors.New("LVM_RECOVERY_REGISTRY_PRESENT: 现有登记须先按原记录核实")
	}
	p, source, pool, facts, err := recoverPoolFacts(s, draft.ResourceID)
	if err != nil {
		return req, nil, err
	}
	op := Operation{Kind: draft.Kind, Source: source, Target: pool, Pool: p, PoolLayout: facts, RegistryDigest: registryDigest(raw)}
	check, err := writeguard.Evaluate(s, poolGuard(op), true)
	if err != nil {
		return req, nil, err
	}
	op.ScopeFingerprint = check.Fingerprint
	req = poolGuard(op)
	req.Parameters, err = jsonParameters(op)
	return req, []string{fmt.Sprintf("核对 %s 上原 Quickstart 空池的身份、标签和 thin 状态", source.Name), "仅补回系统归属登记，不格式化、不删除现有数据", "恢复后可另行核对并删除空池，来源分区保留"}, err
}

func (m *Service) recoverPool(ctx context.Context, op Operation) error {
	return lease.Run(ctx, "恢复系统存储池登记", func() error {
		registry, raw, err := m.store.Load()
		if err != nil || raw != nil || len(registry.Pools) != 0 || len(registry.Volumes) != 0 || registryDigest(raw) != op.RegistryDigest {
			return errors.New("OWNERSHIP_CHANGED")
		}
		s := m.reader.Snapshot(ctx, true)
		p, source, pool, facts, err := recoverPoolFacts(s, op.Target.ID)
		if err != nil || !sameJSON(p, op.Pool) || source.ID != op.Source.ID || source.Identity != op.Source.Identity || source.CurrentPath != op.Source.CurrentPath || pool.Identity != op.Target.Identity || !sameJSON(facts, op.PoolLayout) {
			return errors.New("LVM_RECOVERY_PROOF_CHANGED")
		}
		check, err := writeguard.Evaluate(s, poolGuard(op), true)
		if err != nil || check.Fingerprint != op.ScopeFingerprint {
			return errors.New("LVM_RECOVERY_SCOPE_CHANGED")
		}
		registry.Pools = append(registry.Pools, p)
		return m.store.Save(registry, raw)
	})
}
