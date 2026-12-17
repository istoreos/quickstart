package lvm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type poolRemovalKey struct{}

// emptyPoolFacts is deliberately stricter than volume allocation. Removing a
// PV is admitted only when the registered pool contains no volume and the VG
// contains exactly the thin pool's own internal LVs. A name or an unmounted
// filesystem is never proof that a PV is disposable.
func emptyPoolFacts(s inventory.Snapshot, registry ownership.Registry, p ownership.Pool) (inventory.Resource, inventory.Resource, inventory.Resource, error) {
	for _, v := range registry.Volumes {
		if v.PoolID == p.ID {
			return inventory.Resource{}, inventory.Resource{}, inventory.Resource{}, errors.New("LVM_POOL_HAS_VOLUMES: 请先在卷详情中解除使用并删除全部卷")
		}
	}
	source, vg, pool, err := poolFacts(s, p)
	if err != nil {
		return source, vg, pool, err
	}
	if source.Protected || source.ReadOnly || pool.Protected || pool.ReadOnly || len(source.Mounts) > 0 || len(vg.Mounts) > 0 || len(pool.Mounts) > 0 {
		return source, vg, pool, errors.New("LVM_POOL_IN_USE: 来源或存储池仍在使用")
	}
	if err = validateContents(s, registry, p, ""); err != nil {
		return source, vg, pool, err
	}
	roles := map[string]bool{"private,thin,pool,data": false, "private,thin,pool,metadata": false, "private,pool,spare": false}
	count := 0
	for _, r := range s.Resources {
		if (r.Kind != "lv" && r.Kind != "thin-pool") || r.Details["vgUUID"] != p.VGUUID {
			continue
		}
		count++
		if r.ID == pool.ID {
			continue
		}
		role := r.Details["lv_role"]
		if _, ok := roles[role]; !ok || roles[role] || r.Protected || r.ReadOnly || len(r.Mounts) > 0 {
			return source, vg, pool, errors.New("LVM_POOL_LAYOUT_CHANGED: 发现未知或正在使用的池内结构")
		}
		for _, c := range r.Consumers {
			if !strings.HasPrefix(c.ID, "holder:") {
				return source, vg, pool, errors.New("LVM_POOL_IN_USE: 池内部组件仍被使用")
			}
		}
		roles[role] = true
	}
	if count != 4 || !roles["private,thin,pool,data"] || !roles["private,thin,pool,metadata"] || !roles["private,pool,spare"] {
		return source, vg, pool, errors.New("LVM_POOL_LAYOUT_CHANGED: thin 池内部结构未完整核实")
	}
	for _, r := range []inventory.Resource{source, vg, pool} {
		for _, c := range r.Consumers {
			if !strings.HasPrefix(c.ID, "holder:") && !(r.ID == source.ID && c.ID == "signature") {
				return source, vg, pool, errors.New("LVM_POOL_IN_USE: 来源、VG 或池仍有关联使用方")
			}
		}
	}
	return source, vg, pool, nil
}

func partialPoolFacts(s inventory.Snapshot, registry ownership.Registry, p ownership.Pool) (inventory.Resource, inventory.Resource, error) {
	if !fresh(s, "blocks") || !fresh(s, "lvm") || !fresh(s, "system-ownership") || p.State != "ready" {
		return inventory.Resource{}, inventory.Resource{}, errors.New("LVM_REMOVAL_FACTS_UNKNOWN")
	}
	for _, fact := range s.Sources {
		if fact.ID == "root-recovery" && fact.ReadState != inventory.Fresh {
			return inventory.Resource{}, inventory.Resource{}, errors.New("LVM_ROOT_POINTS_UNKNOWN")
		}
	}
	for _, v := range registry.Volumes {
		if v.PoolID == p.ID {
			return inventory.Resource{}, inventory.Resource{}, errors.New("LVM_POOL_HAS_VOLUMES")
		}
	}
	vg, ok := s.Resource("vg:" + p.VGUUID)
	if !ok || vg.Owner != "system" && vg.Owner != "unknown" || vg.Protected || vg.ReadOnly || vg.Name != p.VGName || vg.Details["pvCount"] != "1" || !hasTag(vg.Details["vgTags"], p.Tag) || len(vg.Parents) != 1 || len(vg.Mounts) != 0 || len(vg.Consumers) != 0 {
		return inventory.Resource{}, vg, errors.New("LVM_VG_PROOF_CHANGED")
	}
	source, ok := s.Resource(vg.Parents[0])
	if !ok || source.Owner != "system" && source.Owner != "unknown" || source.Protected || source.ReadOnly || source.Details["pvUUID"] != p.PVUUID || source.Details["vgUUID"] != p.VGUUID || source.Filesystem != "LVM2_member" || len(source.Mounts) != 0 {
		return source, vg, errors.New("LVM_PV_PROOF_CHANGED")
	}
	proof, err := QualifiedSource(s, source)
	if err != nil || !ownership.MatchesRegisteredSource(p.Source, proof) {
		return source, vg, errors.New("LVM_SOURCE_PROOF_CHANGED")
	}
	for _, c := range source.Consumers {
		if c.ID != "signature" {
			return source, vg, errors.New("LVM_SOURCE_IN_USE")
		}
	}
	if len(layout(s, p.VGUUID)) != 0 {
		return source, vg, errors.New("LVM_POOL_LAYOUT_CHANGED: VG 中仍有逻辑卷")
	}
	return source, vg, nil
}

// orphanPVFacts covers a task interrupted after VG removal. The registry's
// pinned source and PV UUID are required; an arbitrary LVM2_member is never
// eligible for this recovery path.
func orphanPVFacts(s inventory.Snapshot, registry ownership.Registry, p ownership.Pool) (inventory.Resource, int, error) {
	if !fresh(s, "blocks") || !fresh(s, "lvm") || !fresh(s, "system-ownership") || p.State != "ready" {
		return inventory.Resource{}, 0, errors.New("LVM_REMOVAL_FACTS_UNKNOWN")
	}
	for _, fact := range s.Sources {
		if fact.ID == "root-recovery" && fact.ReadState != inventory.Fresh {
			return inventory.Resource{}, 0, errors.New("LVM_ROOT_POINTS_UNKNOWN")
		}
	}
	for _, v := range registry.Volumes {
		if v.PoolID == p.ID {
			return inventory.Resource{}, 0, errors.New("LVM_POOL_HAS_VOLUMES")
		}
	}
	if _, ok := s.Resource("vg:" + p.VGUUID); ok || len(layout(s, p.VGUUID)) != 0 {
		return inventory.Resource{}, 0, errors.New("LVM_VG_REMOVAL_NOT_OBSERVED")
	}
	for _, source := range s.Resources {
		if source.Kind != "partition" && source.Kind != "disk" {
			continue
		}
		proof, err := QualifiedSource(s, source)
		if err != nil || !ownership.MatchesRegisteredSource(p.Source, proof) {
			continue
		}
		if source.Protected || source.ReadOnly || source.ReadState != inventory.Fresh || source.Owner == "incus" || len(source.Mounts) != 0 || source.Details["vgUUID"] != "" {
			return source, 0, errors.New("LVM_PV_SOURCE_CHANGED")
		}
		for _, c := range source.Consumers {
			if c.ID != "signature" {
				return source, 0, errors.New("LVM_SOURCE_IN_USE")
			}
		}
		if source.Details["pvUUID"] == p.PVUUID && source.Filesystem == "LVM2_member" {
			return source, 2, nil
		}
		if source.Details["pvUUID"] == "" && source.Filesystem == "" && len(source.Consumers) == 0 {
			return source, 3, nil
		}
		return source, 0, errors.New("LVM_PV_PROOF_CHANGED")
	}
	return inventory.Resource{}, 0, errors.New("LVM_SOURCE_PROOF_CHANGED")
}

func (m *Service) compileFinishDeletePool(s inventory.Snapshot, draft Draft) (writeguard.Request, []string, error) {
	req := writeguard.Request{Action: "system-lvm"}
	if draft.Name != "" || draft.Purpose != "" || draft.Bytes != "" || draft.Initialization != "" || draft.MountPoint != "" || draft.AutoMount != nil {
		return req, nil, errors.New("LVM_OPERATION_FIELDS_INVALID")
	}
	target, ok := s.Resource(draft.ResourceID)
	if !ok || target.Kind != "vg" && target.Kind != "partition" && target.Kind != "disk" {
		return req, nil, errors.New("LVM_PARTIAL_SOURCE_REQUIRED")
	}
	registry, raw, err := m.store.Load()
	if err != nil {
		return req, nil, err
	}
	var p ownership.Pool
	for _, candidate := range registry.Pools {
		matched := candidate.VGUUID == target.Identity.UUID && target.Kind == "vg"
		if target.Kind != "vg" {
			proof, e := QualifiedSource(s, target)
			matched = e == nil && ownership.MatchesRegisteredSource(candidate.Source, proof)
		}
		if matched {
			p = candidate
			break
		}
	}
	if p.ID == "" {
		return req, nil, errors.New("LVM_REGISTERED_OWNER_REQUIRED")
	}
	var source inventory.Resource
	if target.Kind == "vg" {
		var vg inventory.Resource
		source, vg, err = partialPoolFacts(s, registry, p)
		if err == nil && vg.ID != target.ID {
			err = errors.New("LVM_VG_PROOF_CHANGED")
		}
	} else {
		source, _, err = orphanPVFacts(s, registry, p)
		if err == nil && source.ID != target.ID {
			err = errors.New("LVM_PV_SOURCE_CHANGED")
		}
	}
	if err != nil {
		return req, nil, err
	}
	op := Operation{Kind: draft.Kind, Source: source, Target: target, Pool: p, RegistryDigest: registryDigest(raw)}
	check, err := writeguard.Evaluate(s, poolGuard(op), true)
	if err != nil {
		return req, nil, err
	}
	op.ScopeFingerprint = check.Fingerprint
	req = poolGuard(op)
	req.Parameters, err = jsonParameters(op)
	return req, []string{fmt.Sprintf("继续删除 %s 的系统存储池", source.Name), "只清理已核实的剩余标记与归属登记；来源分区保留"}, err
}

func (m *Service) compileDeletePool(_ context.Context, s inventory.Snapshot, draft Draft) (writeguard.Request, []string, error) {
	req := writeguard.Request{Action: "system-lvm"}
	if draft.Name != "" || draft.Purpose != "" || draft.Bytes != "" || draft.Initialization != "" || draft.MountPoint != "" || draft.AutoMount != nil {
		return req, nil, errors.New("LVM_OPERATION_FIELDS_INVALID")
	}
	target, ok := s.Resource(draft.ResourceID)
	if !ok || target.Kind != "thin-pool" {
		return req, nil, errors.New("LVM_POOL_TARGET_REQUIRED")
	}
	registry, raw, err := m.store.Load()
	if err != nil {
		return req, nil, err
	}
	var p ownership.Pool
	for _, candidate := range registry.Pools {
		if candidate.PoolUUID == target.Identity.UUID {
			p = candidate
			break
		}
	}
	if p.ID == "" {
		return req, nil, errors.New("LVM_REGISTERED_OWNER_REQUIRED: 只能删除本模块登记的系统存储池")
	}
	source, _, pool, err := emptyPoolFacts(s, registry, p)
	if err != nil {
		return req, nil, err
	}
	if pool.ID != target.ID || pool.Identity != target.Identity {
		return req, nil, errors.New("LVM_POOL_PROOF_CHANGED")
	}
	op := Operation{Kind: draft.Kind, Source: source, Target: pool, Pool: p, RegistryDigest: registryDigest(raw), PoolLayout: layout(s, p.VGUUID)}
	check, err := writeguard.Evaluate(s, poolGuard(op), true)
	if err != nil {
		return req, nil, err
	}
	op.ScopeFingerprint = check.Fingerprint
	req = poolGuard(op)
	req.Parameters, err = jsonParameters(op)
	return req, []string{fmt.Sprintf("删除 %s 的空存储池、专属 VG 与 PV 标记", source.Name), "保留来源硬盘和分区表；完成后可在硬盘与分区中重新设置", "若任一步失败，停止后续写入并保留任务记录"}, err
}

func jsonParameters(op Operation) ([]byte, error) {
	return json.Marshal(Parameters{Operations: []Operation{op}})
}

// The task checks the exact registered PV and each observed phase before any
// next command. Partial removal is never replayed from an old signed plan.
func (m *Service) deletePool(ctx context.Context, op Operation) error {
	registry, raw, err := m.store.Load()
	if err != nil {
		return err
	}
	if registryDigest(raw) != op.RegistryDigest {
		return errors.New("OWNERSHIP_CHANGED")
	}
	phase := 0
	if op.Kind == "finish-delete-system-pool" {
		phase = 1
		if op.Target.Kind != "vg" {
			phase = 2
			if op.Source.Details["pvUUID"] == "" {
				phase = 3
			}
		}
	}
	check := func(ctx context.Context) error {
		_, current, e := m.store.Load()
		if e != nil || registryDigest(current) != op.RegistryDigest {
			return errors.New("OWNERSHIP_CHANGED")
		}
		s := m.reader.Snapshot(ctx, true)
		if !fresh(s, "blocks") || !fresh(s, "lvm") {
			return errors.New("LVM_REMOVAL_FACTS_UNKNOWN")
		}
		source, ok := s.Resource(op.Source.ID)
		if !ok || source.Identity != op.Source.Identity || source.CurrentPath != op.Source.CurrentPath || source.Protected || source.ReadOnly {
			return errors.New("LVM_PV_SOURCE_CHANGED")
		}
		proof, e := QualifiedSource(s, source)
		if e != nil || !ownership.MatchesRegisteredSource(op.Pool.Source, proof) {
			return errors.New("LVM_SOURCE_PROOF_CHANGED")
		}
		if phase == 0 {
			_, _, pool, e := emptyPoolFacts(s, registry, op.Pool)
			if e != nil || pool.ID != op.Target.ID || !sameJSON(layout(s, op.Pool.VGUUID), op.PoolLayout) {
				return errors.New("LVM_POOL_LAYOUT_CHANGED")
			}
			guard, e := writeguard.Evaluate(s, poolGuard(op), true)
			if e != nil || guard.Fingerprint != op.ScopeFingerprint {
				return errors.New("LVM_SCOPE_CHANGED")
			}
			return nil
		}
		if !fresh(s, "lvm") || len(layout(s, op.Pool.VGUUID)) != 0 {
			return errors.New("LVM_POOL_REMOVAL_NOT_OBSERVED")
		}
		vg, hasVG := s.Resource("vg:" + op.Pool.VGUUID)
		if phase == 1 {
			if _, _, e := partialPoolFacts(s, registry, op.Pool); e != nil || !hasVG || vg.Name != op.Pool.VGName {
				return errors.New("LVM_VG_PROOF_CHANGED")
			}
			if op.Kind == "finish-delete-system-pool" {
				guard, e := writeguard.Evaluate(s, poolGuard(op), true)
				if e != nil || guard.Fingerprint != op.ScopeFingerprint {
					return errors.New("LVM_SCOPE_CHANGED")
				}
			}
		}
		if phase >= 2 && (hasVG || source.Details["vgUUID"] != "") {
			return errors.New("LVM_VG_REMOVAL_NOT_OBSERVED")
		}
		if phase >= 2 && op.Kind == "finish-delete-system-pool" && op.Target.Kind != "vg" {
			_, observed, e := orphanPVFacts(s, registry, op.Pool)
			if e != nil || observed != phase {
				return errors.New("LVM_PV_PROOF_CHANGED")
			}
			if phase == 2 {
				guard, e := writeguard.Evaluate(s, poolGuard(op), true)
				if e != nil || guard.Fingerprint != op.ScopeFingerprint {
					return errors.New("LVM_SCOPE_CHANGED")
				}
			}
		}
		if phase == 2 && source.Details["pvUUID"] != op.Pool.PVUUID {
			return errors.New("LVM_PV_PROOF_CHANGED")
		}
		if phase == 3 && (source.Details["pvUUID"] != "" || source.Filesystem != "" || len(source.Mounts) != 0 || len(source.Consumers) != 0) {
			return errors.New("LVM_PV_REMOVAL_NOT_OBSERVED")
		}
		return nil
	}
	bound, err := m.provider.Open(context.WithValue(ctx, poolRemovalKey{}, &phase), op.Source, check)
	if err != nil {
		return err
	}
	defer bound.Close()
	deleter, ok := bound.(interface {
		DeleteThinPool(context.Context, ownership.Pool) error
		DeleteVG(context.Context, ownership.Pool) error
		DeletePV(context.Context, ownership.Pool) error
	})
	if !ok {
		return errors.New("LVM_POOL_DELETE_UNAVAILABLE")
	}
	steps := []func(context.Context, ownership.Pool) error{deleter.DeleteThinPool, deleter.DeleteVG, deleter.DeletePV}
	if phase >= 1 {
		steps = steps[phase:]
	}
	for _, step := range steps {
		if err = step(ctx, op.Pool); err != nil {
			return err
		}
		phase++
		if err = m.wait(ctx, func(_ inventory.Snapshot) (bool, error) { return check(ctx) == nil, nil }); err != nil {
			return err
		}
	}
	return lease.Run(ctx, "移除系统池归属登记", func() error {
		if err := check(ctx); err != nil {
			return err
		}
		remaining := make([]ownership.Pool, 0, len(registry.Pools)-1)
		for _, p := range registry.Pools {
			if p.ID != op.Pool.ID {
				remaining = append(remaining, p)
			}
		}
		registry.Pools = remaining
		return m.store.Save(registry, raw)
	})
}
