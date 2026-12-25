package purpose

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

const filesystemType = "0fc63daf-8483-4772-8e79-3d69d8477de4"
const lvmType = "e6d6d379-f507-44c2-a23c-238f2a3df928"

// layoutRun is deliberately finite: GPT edits, pool creation, then ordinary
// files. A failed run is never resumed implicitly or reversed.
type layoutRun struct {
	service *Service
	p       Parameters
	table   ext4.GPT
	started bool
	created map[uint32]ext4.PartitionInfo
	blocks  map[uint32]inventory.Resource
	known   map[uint32]string
	usage   string
}

func staticSubtree(s inventory.Snapshot, id string) string {
	type fact struct {
		ID, Revision, Path string
		ReadState          inventory.State
		Mounts             []string
		Consumers          []inventory.Consumer
	}
	facts := []fact{}
	for _, r := range descendants(s, id) {
		facts = append(facts, fact{r.ID, r.Revision, r.CurrentPath, r.ReadState, r.Mounts, r.Consumers})
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	raw, _ := json.Marshal(facts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (w *layoutRun) snapshot(ctx context.Context) (inventory.Snapshot, error) {
	s := w.service.reader.Snapshot(ctx, true)
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		if !fresh(s, id) {
			return s, fmt.Errorf("PURPOSE_SOURCE_UNKNOWN: %s", id)
		}
	}
	if s.UsageRevision != w.usage || inventory.UsageRevision(s.UsageFacts) != w.usage {
		return s, errors.New("PURPOSE_USAGE_CHANGED: 应用或挂载引用已变化，停止后续写入")
	}
	parent, ok := s.Resource(w.p.Parent.ID)
	if !ok || parent.ReadState != inventory.Fresh || !parent.Identity.Reliable || parent.Identity != w.p.Parent.Identity || parent.CurrentPath != w.p.Parent.CurrentPath || parent.Details["majorMinor"] != w.p.Parent.Details["majorMinor"] || parent.Protected != w.p.Parent.Protected || parent.ReadOnly || !slices.Equal(parent.Parents, w.p.Parent.Parents) {
		return s, errors.New("PURPOSE_PARENT_CHANGED")
	}
	if parent.Owner == "incus" || parent.Details["holdersState"] == "unknown" || !slices.Equal(parent.Consumers, w.p.Parent.Consumers) || !slices.Equal(parent.Mounts, w.p.Parent.Mounts) {
		return s, errors.New("PURPOSE_PARENT_USAGE_CHANGED")
	}
	_, size, sector, err := sourceGeometry(s, parent)
	expected, e := quantity(w.p.Parent.Capacity.BlockBytes)
	if err != nil || e != nil || size != expected || sector != w.p.Sector {
		return s, errors.New("PURPOSE_PARENT_GEOMETRY_CHANGED")
	}
	for _, cap := range w.p.Capabilities {
		if !s.Has(cap) {
			return s, fmt.Errorf("PURPOSE_CAPABILITY_CHANGED: %s", cap)
		}
	}
	if w.table.Digest != "" {
		table, err := w.service.blocks.GPT(ctx, parent)
		if err != nil {
			return s, err
		}
		if table.Digest != w.table.Digest {
			return s, errors.New("PURPOSE_GPT_CHANGED")
		}
	}
	for n, expected := range w.known {
		r, ok := s.Resource(w.blocks[n].ID)
		if !ok || staticSubtree(s, r.ID) != expected {
			return s, errors.New("PURPOSE_CREATED_RESOURCE_CHANGED")
		}
	}
	if !w.started {
		check, err := writeguard.Evaluate(s, initialGuard(w.p), true)
		if err != nil {
			return s, err
		}
		if check.Fingerprint != w.p.ScopeFingerprint {
			return s, errors.New("PURPOSE_SCOPE_CHANGED")
		}
		return s, nil
	}
	if w.p.ResetDisk {
		known := map[string]bool{}
		for _, block := range w.blocks {
			for _, r := range descendants(s, block.ID) {
				known[r.ID] = true
			}
		}
		parts, err := w.table.Partitions()
		if err != nil {
			return s, err
		}
		for _, r := range descendants(s, parent.ID) {
			if r.ID == parent.ID || known[r.ID] {
				continue
			}
			if r.Kind != "unallocated-range" || len(r.Parents) != 1 || r.Parents[0] != parent.ID || r.ReadState != inventory.Fresh {
				return s, errors.New("PURPOSE_UNEXPECTED_CHILD: 重新分区后出现未确认子资源")
			}
			bounds, err := selectedBounds(r, w.p.Sector)
			if err != nil || bounds.Start < w.table.First || bounds.End > w.table.Last {
				return s, errors.New("PURPOSE_FREE_RANGE_CHANGED")
			}
			for _, part := range parts {
				if bounds.Start <= part.Bounds.End && bounds.End >= part.Bounds.Start {
					return s, errors.New("PURPOSE_FREE_RANGE_OVERLAP")
				}
			}
		}
	}
	// Only our individually verified new subtrees and parent table metadata are
	// projected back. Unknown descendants are checked against their last known
	// static facts above, and every raw GPT edit is checked separately.
	remove := map[string]bool{}
	if w.p.ResetDisk {
		for _, r := range descendants(s, parent.ID) {
			remove[r.ID] = true
		}
	} else {
		for _, block := range w.blocks {
			for _, r := range descendants(s, block.ID) {
				remove[r.ID] = true
			}
		}
		for _, r := range w.p.Original {
			remove[r.ID] = true
		}
	}
	projected := s
	projected.Resources = nil
	for _, r := range s.Resources {
		if r.ID == parent.ID || remove[r.ID] {
			continue
		}
		projected.Resources = append(projected.Resources, r)
	}
	projected.Resources = append(projected.Resources, w.p.Parent)
	for _, r := range w.p.Original {
		if r.ID != parent.ID {
			projected.Resources = append(projected.Resources, r)
		}
	}
	check, err := writeguard.Evaluate(projected, initialGuard(w.p), true)
	if err != nil {
		return s, err
	}
	if check.Fingerprint != w.p.ScopeFingerprint {
		return s, errors.New("PURPOSE_RETAINED_SCOPE_CHANGED")
	}
	return s, nil
}

func (w *layoutRun) runParted(ctx context.Context, phase string, target inventory.Resource, args ...string) error {
	s, err := w.snapshot(ctx)
	if err != nil {
		return err
	}
	parent, _ := s.Resource(w.p.Parent.ID)
	req := writeguard.Request{Action: "purpose-layout", Targets: []writeguard.Target{{ID: target.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return err
	}
	return w.service.blocks.RunBlock(ctx, phase, "parted", ext4.BlockIntent{Source: parent, Request: req, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: w.usage}, args...)
}

func (w *layoutRun) readChanged(ctx context.Context, slot uint32) (ext4.GPT, []ext4.PartitionInfo, error) {
	table, err := w.service.blocks.GPT(ctx, w.p.Parent)
	if err != nil {
		return table, nil, err
	}
	if err = w.table.Retained(table, []uint32{slot}); err != nil {
		return table, nil, err
	}
	parts, err := table.Partitions()
	return table, parts, err
}

func wait(ctx context.Context, match func(inventory.Snapshot) (bool, error), reader Reader) error {
	deadline := time.Now().Add(15 * time.Second)
	for {
		done, err := match(reader.Snapshot(ctx, true))
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("PURPOSE_KERNEL_TIMEOUT: 未观察到预期结果；保留当前状态，不重放")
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

func (w *layoutRun) capture(ctx context.Context, n uint32) error {
	s := w.service.reader.Snapshot(ctx, true)
	r, ok := s.Resource(w.blocks[n].ID)
	if !ok {
		return errors.New("PURPOSE_CREATED_PARTITION_MISSING")
	}
	w.blocks[n] = r
	w.known[n] = staticSubtree(s, r.ID)
	return nil
}

func (w *layoutRun) observePartition(ctx context.Context, part Part, entry ext4.PartitionInfo) error {
	return wait(ctx, func(s inventory.Snapshot) (bool, error) {
		if !fresh(s, "blocks") {
			return false, errors.New("PURPOSE_BLOCKS_UNKNOWN")
		}
		for _, r := range s.Resources {
			if r.Kind != "partition" || len(r.Parents) != 1 || r.Parents[0] != w.p.Parent.ID || !strings.EqualFold(r.Identity.UUID, entry.UUID) {
				continue
			}
			b, err := selectedBounds(r, w.p.Sector)
			if err != nil {
				return false, err
			}
			if b != part.Bounds || !r.Identity.Reliable || r.ReadState != inventory.Fresh {
				return false, errors.New("PURPOSE_KERNEL_PARTITION_MISMATCH")
			}
			w.blocks[part.Number] = r
			w.known[part.Number] = staticSubtree(s, r.ID)
			return true, nil
		}
		return false, nil
	}, w.service.reader)
}

func (w *layoutRun) reset(ctx context.Context) error {
	if err := w.runParted(ctx, "创建已确认整盘GPT", w.p.Source, "--script", w.p.Parent.CurrentPath, "mklabel", "gpt"); err != nil {
		return err
	}
	t, err := w.service.blocks.GPT(ctx, w.p.Parent)
	if err != nil {
		return err
	}
	parts, err := t.Partitions()
	size, e := quantity(w.p.Parent.Capacity.BlockBytes)
	if err != nil || e != nil || len(parts) != 0 || t.Sector != w.p.Sector || t.Total != size/w.p.Sector || t.Count != 128 || t.EntrySize != 128 || t.EntryStart != 2 || t.First != 2+16384/w.p.Sector || t.BackupEntries != t.Total-1-16384/w.p.Sector || t.Last != t.BackupEntries-1 {
		return errors.New("PURPOSE_EMPTY_GPT_MISMATCH")
	}
	w.table, w.started = t, true
	return wait(ctx, func(s inventory.Snapshot) (bool, error) {
		for _, r := range s.Resources {
			if r.Kind == "partition" && slices.Contains(r.Parents, w.p.Parent.ID) {
				return false, nil
			}
		}
		return fresh(s, "blocks"), nil
	}, w.service.reader)
}

func (w *layoutRun) removeSelected(ctx context.Context) error {
	if err := w.runParted(ctx, "仅删除已确认分区表项", w.p.Source, "--script", w.p.Parent.CurrentPath, "rm", fmt.Sprint(w.p.ReplacedNumber)); err != nil {
		return err
	}
	t, parts, err := w.readChanged(ctx, w.p.ReplacedNumber)
	if err != nil {
		return err
	}
	for _, part := range parts {
		if part.Number == w.p.ReplacedNumber {
			return errors.New("PURPOSE_DELETE_NOT_OBSERVED")
		}
	}
	w.table, w.started = t, true
	return wait(ctx, func(s inventory.Snapshot) (bool, error) {
		_, exists := s.Resource(w.p.Source.ID)
		return fresh(s, "blocks") && !exists, nil
	}, w.service.reader)
}

func (w *layoutRun) createPartition(ctx context.Context, part Part) error {
	s, err := w.snapshot(ctx)
	if err != nil {
		return err
	}
	target := w.p.Source
	if w.started {
		found := false
		for _, r := range s.Resources {
			if r.Kind != "unallocated-range" || !slices.Contains(r.Parents, w.p.Parent.ID) {
				continue
			}
			bounds, e := selectedBounds(r, w.p.Sector)
			if e == nil && bounds.Start <= part.Bounds.Start && bounds.End >= part.Bounds.End {
				target = r
				found = true
				break
			}
		}
		if !found {
			return errors.New("PURPOSE_FREE_RANGE_NOT_OBSERVED")
		}
	}
	if part.Bounds.Start < w.p.Clear.Start || part.Bounds.End > w.p.Clear.End {
		return errors.New("PURPOSE_WRITE_OUTSIDE_APPROVED_RANGE")
	}
	if err = w.service.blocks.ClearLayoutRange(ctx, ext4.LayoutRangeClear{Disk: w.p.Parent, Bounds: part.Bounds, GPTDigest: w.table.Digest, OldUUIDs: w.p.OldUUIDs, Action: "purpose-layout"}); err != nil {
		return err
	}
	args := []string{"--script", "--align", "none", w.p.Parent.CurrentPath, "unit", "s", "mkpart", part.Name, "ext4", fmt.Sprint(part.Bounds.Start) + "s", fmt.Sprint(part.Bounds.End) + "s"}
	if err = w.runParted(ctx, "在确认范围创建用途分区", target, args...); err != nil {
		return err
	}
	t, parts, err := w.readChanged(ctx, part.Number)
	if err != nil {
		return err
	}
	var actual ext4.PartitionInfo
	for _, entry := range parts {
		if entry.Number == part.Number {
			actual = entry
		}
	}
	if actual.Number == 0 || actual.Bounds != part.Bounds || actual.Name != part.Name || actual.TypeGUID != filesystemType || actual.UUID == "00000000-0000-0000-0000-000000000000" {
		return errors.New("PURPOSE_CREATED_GPT_ENTRY_MISMATCH")
	}
	w.table, w.started = t, true
	w.created[part.Number] = actual
	if err = w.observePartition(ctx, part, actual); err != nil {
		return err
	}
	if part.Purpose == "files" {
		return nil
	}
	block := w.blocks[part.Number]
	beforeEntry := t.EntryBytes(part.Number)
	if err = w.runParted(ctx, "标记应用专属LVM分区", block, "--script", w.p.Parent.CurrentPath, "set", fmt.Sprint(part.Number), "lvm", "on"); err != nil {
		return err
	}
	after, entries, err := w.readChanged(ctx, part.Number)
	if err != nil {
		return err
	}
	raw := after.EntryBytes(part.Number)
	if len(raw) != len(beforeEntry) || len(raw) < 128 || !bytes.Equal(raw[16:], beforeEntry[16:]) {
		return errors.New("PURPOSE_LVM_FLAG_CHANGED_OTHER_FIELDS")
	}
	for _, entry := range entries {
		if entry.Number == part.Number {
			actual = entry
		}
	}
	if actual.TypeGUID != lvmType {
		return errors.New("PURPOSE_LVM_FLAG_NOT_OBSERVED")
	}
	w.table = after
	w.created[part.Number] = actual
	return w.observePartition(ctx, part, actual)
}

func (w *layoutRun) clear(ctx context.Context, part Part) error {
	s, err := w.snapshot(ctx)
	if err != nil {
		return err
	}
	block, _ := s.Resource(w.blocks[part.Number].ID)
	req := writeguard.Request{Action: "purpose-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return err
	}
	if err = w.service.blocks.ClearHeader(ctx, ext4.BlockIntent{Source: block, Request: req, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: w.usage}); err != nil {
		return err
	}
	if err = wait(ctx, func(s inventory.Snapshot) (bool, error) {
		r, ok := s.Resource(block.ID)
		return fresh(s, "blocks") && ok && r.Filesystem == "" && r.Details["pvUUID"] == "", nil
	}, w.service.reader); err != nil {
		return err
	}
	return w.capture(ctx, part.Number)
}

func (m *Service) applyLayout(ctx context.Context, p Parameters, ownerSession string) error {
	w := &layoutRun{service: m, p: p, table: p.Before, created: map[uint32]ext4.PartitionInfo{}, blocks: map[uint32]inventory.Resource{}, known: map[uint32]string{}, usage: p.UsageRevision}
	if _, err := w.snapshot(ctx); err != nil {
		return err
	}
	for _, uuid := range p.OldUUIDs {
		if _, err := w.snapshot(ctx); err != nil {
			return err
		}
		if err := m.blocks.Fstab(ctx, uuid, "", false); err != nil {
			return err
		}
	}
	if p.ResetDisk {
		if err := w.reset(ctx); err != nil {
			return err
		}
	} else if p.ReplacedNumber != 0 {
		if err := w.removeSelected(ctx); err != nil {
			return err
		}
	}
	for _, part := range p.Parts {
		if err := w.createPartition(ctx, part); err != nil {
			return err
		}
	}
	for _, part := range p.Parts {
		if err := w.clear(ctx, part); err != nil {
			return err
		}
	}
	for _, part := range p.Parts {
		if part.Purpose == "files" {
			continue
		}
		if part.Purpose == "host" {
			if m.hosts == nil {
				return errors.New("PURPOSE_HOST_RECEIVER_UNAVAILABLE")
			}
			snap, e := w.snapshot(ctx)
			if e != nil {
				return e
			}
			step, e := m.hosts.LayoutStep(ctx, snap, w.blocks[part.Number].ID, part.Pool.VGName, ownerSession)
			if e != nil {
				return e
			}
			if e = step.Run(ctx); e != nil {
				return e
			}
			if e = w.capture(ctx, part.Number); e != nil {
				return e
			}
			continue
		}
		if part.Purpose != "apps" || m.apps == nil || part.PoolCapacity == nil {
			return errors.New("PURPOSE_RECEIVER_UNAVAILABLE")
		}
		s, err := w.snapshot(ctx)
		if err != nil {
			return err
		}
		step, err := m.apps.LayoutStep(ctx, s, w.blocks[part.Number].ID, part.Pool, *part.PoolCapacity)
		if err != nil {
			return err
		}
		if err = step.Run(ctx); err != nil {
			return err
		}
		if err = w.capture(ctx, part.Number); err != nil {
			return err
		}
	}
	for _, part := range p.Parts {
		if part.Purpose != "files" {
			continue
		}
		if m.files == nil {
			return errors.New("PURPOSE_FILES_UNAVAILABLE")
		}
		s, err := w.snapshot(ctx)
		if err != nil {
			return err
		}
		steps, err := m.files.LayoutSteps(ctx, s, w.blocks[part.Number].ID, p.MountPoint, part.FSUUID)
		if err != nil {
			return err
		}
		for i, step := range steps {
			if _, err = w.snapshot(ctx); err != nil {
				return err
			}
			if err = lease.Run(ctx, step.Name, func() error { return step.Run(ctx) }); err != nil {
				return err
			}
			if i == len(steps)-1 {
				facts := append([]inventory.UsageFact(nil), p.Usage...)
				facts = append(facts, inventory.UUIDMountUsage(part.FSUUID, p.MountPoint))
				w.usage = inventory.UsageRevision(facts)
			}
			if err = w.capture(ctx, part.Number); err != nil {
				return err
			}
		}
	}
	_, err := w.snapshot(ctx)
	return err
}
