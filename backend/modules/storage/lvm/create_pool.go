package lvm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func sameJSON(a, b any) bool {
	first, _ := json.Marshal(a)
	second, _ := json.Marshal(b)
	return bytes.Equal(first, second)
}
func hasTag(raw, tag string) bool {
	for _, t := range strings.Split(raw, ",") {
		if strings.TrimSpace(t) == tag {
			return true
		}
	}
	return false
}
func (m *Service) wait(ctx context.Context, condition func(inventory.Snapshot) (bool, error)) error {
	deadline := time.Now().Add(15 * time.Second)
	for {
		done, err := condition(m.reader.Snapshot(ctx, true))
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("LVM_FACT_TIMEOUT: 未观察到实际结果，停止后续写入，不重放")
		}
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type poolCreation struct {
	service  *Service
	op       Operation
	pool     ownership.Pool
	registry ownership.Registry
	original []byte
	phase    int
	allowed  map[string]inventory.Resource
}

func (w *poolCreation) save(ctx context.Context) error {
	return lease.Run(ctx, "持久保存系统池创建归属", func() error {
		found := false
		for i := range w.registry.Pools {
			if w.registry.Pools[i].ID == w.pool.ID {
				w.registry.Pools[i] = w.pool
				found = true
			}
		}
		if !found {
			w.registry.Pools = append(w.registry.Pools, w.pool)
		}
		if err := w.service.store.Save(w.registry, w.original); err != nil {
			return err
		}
		var err error
		w.registry, w.original, err = w.service.store.Load()
		return err
	})
}
func (w *poolCreation) check(ctx context.Context) error {
	m, op := w.service, w.op
	_, current, err := m.store.Load()
	if err != nil {
		return err
	}
	if !bytes.Equal(current, w.original) {
		return errors.New("OWNERSHIP_CHANGED")
	}
	s := m.reader.Snapshot(ctx, true)
	if op.UsageRevision != "" && s.UsageRevision != op.UsageRevision {
		return errors.New("LAYOUT_USAGE_CHANGED")
	}
	if !fresh(s, "lvm") {
		return errors.New("LVM_REPORT_UNKNOWN")
	}
	r, ok := s.Resource(op.Source.ID)
	if !ok {
		return errors.New("LVM_SOURCE_MISSING")
	}
	proof, err := QualifiedSource(s, r)
	if err != nil {
		return err
	}
	if proof != op.Pool.Source || r.CurrentPath != op.Source.CurrentPath || r.Protected || r.ReadOnly || r.Owner == "incus" || !slices.Equal(r.Parents, op.Source.Parents) || !sameJSON(r.Extent, op.Source.Extent) || r.PartitionTable != op.Source.PartitionTable {
		return errors.New("LVM_SOURCE_CHANGED")
	}
	if op.GPTDigest != "" {
		parent, _ := s.Resource(r.Parents[0])
		table, e := m.provider.GPT(ctx, parent)
		if e != nil {
			return e
		}
		if table.Digest != op.GPTDigest {
			return errors.New("LVM_GPT_CHANGED")
		}
	}
	if w.phase == 0 {
		check, e := writeguard.Evaluate(s, poolGuard(op), true)
		if e != nil {
			return e
		}
		if check.Fingerprint != op.ScopeFingerprint {
			return errors.New("LVM_SCOPE_CHANGED")
		}
		return nil
	}
	if r.Details["pvUUID"] != w.pool.PVUUID || r.Filesystem != "LVM2_member" {
		return errors.New("LVM_PV_CHANGED")
	}
	if w.phase == 1 && r.Details["vgUUID"] != "" {
		return errors.New("LVM_UNEXPECTED_VG")
	}
	if w.phase >= 2 && r.Details["vgUUID"] != w.pool.VGUUID {
		return errors.New("LVM_VG_CHANGED")
	}
	allowedHolders := map[string]bool{}
	for id, expected := range w.allowed {
		actual, ok := s.Resource(id)
		if !ok || actual.Owner == "incus" || actual.ReadState != inventory.Fresh || actual.Identity != expected.Identity || actual.Kind != expected.Kind || actual.Name != expected.Name || !sameJSON(actual.Parents, expected.Parents) || !sameJSON(actual.Capacity.BlockBytes, expected.Capacity.BlockBytes) || actual.Protected || actual.ReadOnly || len(actual.Mounts) > 0 {
			return errors.New("LVM_CREATED_STRUCTURE_CHANGED")
		}
		for _, key := range []string{"vgTags", "pvCount", "vgExtentBytes", "vgUUID", "segtype", "lv_role", "pool_lv", "lv_tags", "chunk_size", "lv_metadata_size"} {
			if actual.Details[key] != expected.Details[key] {
				return errors.New("LVM_CREATED_LAYOUT_CHANGED")
			}
		}
		for _, consumer := range actual.Consumers {
			if !strings.HasPrefix(consumer.ID, "holder:") {
				return errors.New("LVM_CREATED_STRUCTURE_IN_USE")
			}
		}
		if kernel := actual.Details["kernelName"]; kernel != "" {
			allowedHolders["holder:"+kernel] = true
		}
	}
	// Project only proven self-created transitions back to the original guard
	// scope. Unknown children/consumers remain present and therefore fail it.
	projected := s
	projected.Resources = make([]inventory.Resource, 0, len(s.Resources))
	for _, actual := range s.Resources {
		if _, own := w.allowed[actual.ID]; own {
			continue
		}
		if actual.ID == r.ID {
			actual.Owner, actual.Filesystem, actual.Revision, actual.Details = op.Source.Owner, op.Source.Filesystem, op.Source.Revision, op.Source.Details
			consumers := []inventory.Consumer{}
			for _, c := range r.Consumers {
				if c.ID == "signature" && c.Purpose == "已有 LVM2_member 结构，未获准接管" || allowedHolders[c.ID] {
					continue
				}
				consumers = append(consumers, c)
			}
			actual.Consumers = consumers
		}
		projected.Resources = append(projected.Resources, actual)
	}
	// A child under a removed known VG must not disappear from the guard graph.
	for _, actual := range projected.Resources {
		for _, parent := range actual.Parents {
			if _, own := w.allowed[parent]; own {
				return errors.New("LVM_UNEXPECTED_CHILD")
			}
		}
	}
	check, err := writeguard.Evaluate(projected, poolGuard(op), true)
	if err != nil {
		return err
	}
	if check.Fingerprint != op.ScopeFingerprint {
		return errors.New("LVM_SCOPE_CHANGED")
	}
	return nil
}

func (m *Service) createPool(ctx context.Context, op Operation) error {
	registry, original, err := m.store.Load()
	if err != nil {
		return err
	}
	for _, p := range registry.Pools {
		if p.Source.Key == op.Pool.Source.Key || p.ID == op.Pool.ID || p.VGName == op.Pool.VGName {
			return errors.New("LVM_INTENT_EXISTS")
		}
	}
	w := &poolCreation{service: m, op: op, pool: op.Pool, registry: registry, original: original, allowed: map[string]inventory.Resource{}}
	if err = w.check(ctx); err != nil {
		return err
	}
	size, err := blockBytes(op.Source)
	if err != nil {
		return err
	}
	estimate, err := m.provider.MetadataBytes(ctx, size, chunkBytes, metadataMaxThins)
	if err != nil {
		return err
	}
	currentPolicy, err := policy(size, estimate)
	if err != nil {
		return err
	}
	if currentPolicy != op.Policy {
		return errors.New("LVM_CAPACITY_POLICY_CHANGED")
	}
	if err = w.save(ctx); err != nil {
		return err
	}
	bound, err := m.provider.Open(ctx, op.Source, w.check)
	if err != nil {
		return err
	}
	defer bound.Close()
	if err = bound.CreatePV(ctx, w.pool); err != nil {
		return err
	}
	err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
		r, ok := s.Resource(op.Source.ID)
		if !ok || !fresh(s, "lvm") {
			return false, errors.New("LVM_PV_READ_FAILED")
		}
		if r.Details["vgUUID"] != "" {
			return false, errors.New("LVM_UNEXPECTED_VG")
		}
		if r.Details["pvUUID"] == "" {
			return false, nil
		}
		w.pool.PVUUID = r.Details["pvUUID"]
		return true, nil
	})
	if err != nil {
		return err
	}
	w.phase = 1
	if err = w.save(ctx); err != nil {
		return err
	}
	if err = bound.CreateVG(ctx, w.pool); err != nil {
		return err
	}
	err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
		if !fresh(s, "lvm") {
			return false, errors.New("LVM_VG_READ_FAILED")
		}
		matches := []inventory.Resource{}
		for _, r := range s.Resources {
			if r.Kind == "vg" && len(r.Parents) == 1 && r.Parents[0] == op.Source.ID {
				matches = append(matches, r)
			}
		}
		if len(matches) == 0 {
			return false, nil
		}
		if len(matches) != 1 {
			return false, errors.New("LVM_VG_AMBIGUOUS")
		}
		vg := matches[0]
		if vg.Name != w.pool.VGName || !hasTag(vg.Details["vgTags"], w.pool.Tag) || vg.Details["vgExtentBytes"] != fmt.Sprint(extentBytes) || vg.Details["pvCount"] != "1" || vg.Capacity.BlockBytes == nil || *vg.Capacity.BlockBytes != fmt.Sprint(op.Policy.VGBytes) {
			return false, errors.New("LVM_VG_FACT_MISMATCH")
		}
		w.pool.VGUUID = vg.Identity.UUID
		w.allowed[vg.ID] = vg
		return true, nil
	})
	if err != nil {
		return err
	}
	w.phase = 2
	if err = w.save(ctx); err != nil {
		return err
	}
	if err = bound.CreatePool(ctx, w.pool, op.Policy.DataBytes, op.Policy.MetadataBytes, op.Policy.ChunkBytes); err != nil {
		return err
	}
	err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
		if !fresh(s, "lvm") {
			return false, errors.New("LVM_POOL_READ_FAILED")
		}
		poolFound := false
		roles := map[string]int{}
		for _, r := range s.Resources {
			if r.Details["vgUUID"] != w.pool.VGUUID || r.Kind != "lv" && r.Kind != "thin-pool" {
				continue
			}
			actual, e := blockBytes(r)
			if e != nil {
				return false, e
			}
			if r.Kind == "thin-pool" {
				if r.Name != w.pool.PoolName || !hasTag(r.Details["lv_tags"], w.pool.Tag) || actual != op.Policy.DataBytes || r.Details["chunk_size"] != fmt.Sprint(op.Policy.ChunkBytes) || r.Details["lv_metadata_size"] != fmt.Sprint(op.Policy.MetadataBytes) {
					return false, errors.New("LVM_POOL_FACT_MISMATCH")
				}
				w.pool.PoolUUID = r.Identity.UUID
				poolFound = true
			} else {
				role := r.Details["lv_role"]
				expected := uint64(0)
				switch role {
				case "private,thin,pool,data":
					expected = op.Policy.DataBytes
				case "private,thin,pool,metadata", "private,pool,spare":
					expected = op.Policy.MetadataBytes
				default:
					return false, errors.New("LVM_UNEXPECTED_LV")
				}
				if actual != expected {
					return false, errors.New("LVM_INTERNAL_SIZE_MISMATCH")
				}
				roles[role]++
			}
			w.allowed[r.ID] = r
		}
		if !poolFound {
			return false, nil
		}
		for _, role := range []string{"private,thin,pool,data", "private,thin,pool,metadata", "private,pool,spare"} {
			if roles[role] != 1 {
				return false, errors.New("LVM_POOL_METADATA_INCOMPLETE")
			}
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	w.phase = 3
	if err = w.save(ctx); err != nil {
		return err
	}
	if err = bound.SetFullPolicy(ctx, w.pool); err != nil {
		return err
	}
	if err = w.check(ctx); err != nil {
		return err
	}
	snapshot := m.reader.Snapshot(ctx, true)
	pool, ok := snapshot.Resource("lv:" + w.pool.PoolUUID)
	if !ok {
		return errors.New("LVM_POOL_MISSING")
	}
	if err = checkPoolPressure(pool); err != nil {
		return err
	}
	vg, ok := snapshot.Resource("vg:" + w.pool.VGUUID)
	if !ok || vg.Capacity.VGFreeBytes == nil {
		return errors.New("LVM_VG_FREE_UNKNOWN")
	}
	free, e := number(*vg.Capacity.VGFreeBytes)
	if e != nil || free < op.Policy.VGReserveBytes {
		return errors.New("LVM_MAINTENANCE_RESERVE_MISSING")
	}
	w.pool.State = "ready"
	return w.save(ctx)
}
