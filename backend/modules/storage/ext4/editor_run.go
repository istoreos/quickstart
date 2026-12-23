package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type editorCoordinator interface {
	BeginEditor(context.Context, []string) (context.Context, func(), error)
}

type editorExecutionKey struct{}

func (System) BeginEditor(ctx context.Context, names []string) (context.Context, func(), error) {
	if err := (hotplug.Native{}).Ready(ctx); err != nil {
		return ctx, nil, err
	}
	f, err := hotplug.BeginEditor(names)
	if err != nil {
		return ctx, nil, err
	}
	return context.WithValue(lease.WithAuxLock(ctx, f), editorExecutionKey{}, true), func() { f.Close() }, nil
}

type editorRun struct {
	m              *Service
	p              EditorParameters
	table          GPT
	mbr            *MBR
	expected       map[string]string
	blocks         map[string]inventory.Resource
	usage          []inventory.UsageFact
	preparedOwners map[string]bool
}

func editorFact(r inventory.Resource) string {
	return digest([]any{r.ID, r.Identity, r.Revision, r.CurrentPath, r.ReadState, r.ReadOnly, r.Protected, r.Owner, r.Mounts, r.Consumers, r.Details["holdersState"], r.Details["kernelRangeState"]})
}
func (w *editorRun) check(ctx context.Context, allow map[string]bool) (inventory.Snapshot, error) {
	s := w.m.reader.Snapshot(ctx, true)
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		if !sourceFresh(s, id) {
			return s, errors.New("EDITOR_SOURCE_UNKNOWN: " + id)
		}
	}
	if s.UsageRevision != inventory.UsageRevision(w.usage) || inventory.UsageRevision(s.UsageFacts) != s.UsageRevision {
		return s, errors.New("EDITOR_USAGE_CHANGED")
	}
	parent, ok := s.Resource(w.p.Parent.ID)
	if !ok || parent.Identity != w.p.Parent.Identity || parent.CurrentPath != w.p.Parent.CurrentPath || parent.Details["majorMinor"] != w.p.Parent.Details["majorMinor"] || parent.ReadState != inventory.Fresh || parent.ReadOnly {
		return s, errors.New("EDITOR_SOURCE_CHANGED")
	}
	seen := map[string]bool{}
	for _, r := range editorSubtree(s, parent.ID) {
		if r.Kind == "unallocated-range" {
			continue
		}
		seen[r.ID] = true
		if allow[r.ID] {
			continue
		}
		if expected, ok := w.expected[r.ID]; !ok || editorFact(r) != expected {
			return s, errors.New("EDITOR_SCOPE_CHANGED: 资源或占用发生变化：" + r.Name)
		}
	}
	for id := range w.expected {
		if !seen[id] && !allow[id] {
			return s, errors.New("EDITOR_RESOURCE_DISAPPEARED")
		}
	}
	if w.mbr != nil {
		probe, ok := w.m.provider.(mbrReader)
		if !ok {
			return s, errors.New("MBR_SOURCE_UNVERIFIED")
		}
		current, err := probe.MBR(ctx, parent)
		if err != nil || current.Digest != w.mbr.Digest {
			return s, errors.New("MBR_SOURCE_CHANGED")
		}
		_, err = checkMBRRebuild(s, parent, current, false)
		return s, err
	}
	current, err := w.m.editorTable(ctx, parent)
	if err != nil {
		return s, err
	}
	if current.Digest != w.table.Digest {
		return s, errors.New("EDITOR_GPT_CHANGED")
	}
	return s, nil
}
func (w *editorRun) idle(ctx context.Context, s inventory.Snapshot) error {
	resources := []inventory.Resource{}
	var window *Bounds
	if w.p.Scope.RangeID != "" {
		r, _ := resourceIn(originalResources(w.p.Original), w.p.Scope.RangeID)
		b, e := boundsFor(r, w.table.Sector)
		if e != nil {
			return e
		}
		window = &b
	}
	for _, r := range editorSubtree(s, w.p.Parent.ID) {
		if r.ID == w.p.Parent.ID {
			resources = append(resources, r)
			continue
		}
		if r.Kind != "partition" {
			continue
		}
		// Earlier successful owner handoffs intentionally activate their own
		// mappings. Their exact subtrees are still checked by w.check; do not
		// mistake them for a new blocker on a later, separate planned handoff.
		if w.preparedOwners[r.ID] {
			continue
		}
		b, e := boundsFor(r, w.table.Sector)
		if e != nil {
			return e
		}
		if window != nil && !overlaps(*window, b) {
			continue
		}
		if len(r.Mounts) > 0 || r.Protected || r.Details["holdersState"] != "fresh" {
			return errors.New("EDITOR_NOT_IDLE: 所选范围仍在使用或状态未知")
		}
		for _, c := range r.Consumers {
			if strings.HasPrefix(c.ID, "holder:") || strings.HasPrefix(c.ID, "app:") {
				return errors.New("EDITOR_NOT_IDLE: " + c.Purpose)
			}
		}
		resources = append(resources, r)
	}
	return w.m.editorIdle(ctx, resources, false)
}
func resourceIn(resources []inventory.Resource, id string) (inventory.Resource, bool) {
	for _, r := range resources {
		if r.ID == id {
			return r, true
		}
	}
	return inventory.Resource{}, false
}
func (w *editorRun) runTable(ctx context.Context, target inventory.Resource, args ...string) error {
	return w.runMetadata(ctx, target, "parted", args...)
}
func (w *editorRun) runMetadata(ctx context.Context, target inventory.Resource, tool string, args ...string) error {
	s, err := w.check(ctx, nil)
	if err != nil {
		return err
	}
	if err = w.idle(ctx, s); err != nil {
		return err
	}
	parent, _ := s.Resource(w.p.Parent.ID)
	req := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: target.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
	for _, op := range w.p.Operations {
		if w.p.BeforeMBR != nil {
			break
		}
		if op.Original != nil && (op.Original.Filesystem == "exfat" || op.Original.Filesystem == "ntfs") {
			req.Capabilities = append(req.Capabilities, "editor-data-erase")
			break
		}
	}
	if w.p.LegacyWholeDevice != nil && target.ID == w.p.Parent.ID && len(args) == 4 && args[0] == "--script" && args[1] == w.p.Parent.CurrentPath && args[2] == "mklabel" && args[3] == "gpt" {
		req.WholeDeviceReplacement = w.p.LegacyWholeDevice
	}
	if w.mbr != nil {
		req.MBRRebuild, err = mbrAuthorization(s, parent, *w.mbr)
		if err != nil {
			return err
		}
	}
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return err
	}
	expected := w.table.Digest
	if w.mbr != nil {
		return w.m.provider.RunBlock(ctx, "应用已确认MBR清空及GPT重建", tool, BlockIntent{Source: parent, Request: req, Fingerprint: check.Fingerprint, MBRDigest: w.mbr.Digest, UsageRevision: s.UsageRevision}, args...)
	}
	if strings.HasPrefix(expected, "empty:") {
		expected = ""
	}
	return w.m.provider.RunBlock(ctx, "应用已确认分区表变更", tool, BlockIntent{Source: parent, Request: req, Fingerprint: check.Fingerprint, GPTDigest: expected, UsageRevision: s.UsageRevision}, args...)
}
func (w *editorRun) capture(s inventory.Snapshot, id string) {
	for _, r := range editorSubtree(s, id) {
		if r.Kind != "unallocated-range" {
			w.expected[r.ID] = editorFact(r)
		}
	}
}

func (w *editorRun) verifyResiduals(ctx context.Context) error {
	if w.p.BeforeMBR != nil {
		return nil
	}
	bounds := editorResidualBounds(w.p.Operations)
	if len(bounds) == 0 {
		return nil
	}
	probe, ok := w.m.provider.(editorResidualProber)
	if !ok {
		return errors.New("EDITOR_RESIDUAL_PROBE_UNAVAILABLE")
	}
	residuals, err := probe.EditorResiduals(ctx, w.p.Parent, bounds)
	if err != nil {
		return err
	}
	actual, err := normalizeEditorResiduals(residuals, bounds)
	if err != nil || !sameEditorResiduals(plannedEditorResiduals(w.p.Operations), actual) {
		return errors.New("EDITOR_RESIDUAL_CHANGED: 旧文件系统签名已变化，请重新核对方案")
	}
	return nil
}

func (w *editorRun) tables(ctx context.Context) error {
	if err := w.verifyResiduals(ctx); err != nil {
		return err
	}
	if w.mbr != nil {
		if err := w.rebuildMBR(ctx); err != nil {
			return err
		}
	}
	if w.p.Parent.PartitionTable == "" {
		if err := w.runTable(ctx, w.p.Parent, "--script", w.p.Parent.CurrentPath, "mklabel", "gpt"); err != nil {
			return err
		}
		table, err := w.m.provider.GPT(ctx, w.p.Parent)
		if err != nil {
			return err
		}
		parts, err := table.Partitions()
		if err != nil || len(parts) != 0 || table.Sector != w.table.Sector || table.Total != w.table.Total || table.First != w.table.First || table.Last != w.table.Last {
			return errors.New("EDITOR_NEW_GPT_MISMATCH")
		}
		w.table = table
		s := w.m.reader.Snapshot(ctx, true)
		parent, _ := s.Resource(w.p.Parent.ID)
		if w.p.LegacyWholeDevice != nil {
			for _, original := range w.p.Original {
				if original.ID != w.p.Parent.ID {
					delete(w.expected, original.ID)
				}
			}
		}
		w.expected[parent.ID] = editorFact(parent)
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
	}
	for _, op := range w.p.Operations {
		if op.Kind != "delete" || w.p.BeforeMBR != nil {
			continue
		}
		if err := w.runTable(ctx, *op.Original, "--script", w.p.Parent.CurrentPath, "rm", fmt.Sprint(op.Number)); err != nil {
			return err
		}
		after, err := w.m.provider.GPT(ctx, w.p.Parent)
		if err != nil {
			return err
		}
		if err = w.table.Retained(after, []uint32{op.Number}); err != nil {
			return err
		}
		if !emptyEntry(after.entry(op.Number)) {
			return errors.New("EDITOR_DELETE_NOT_OBSERVED")
		}
		w.table = after
		for _, r := range editorSubtree(inventory.Snapshot{Resources: originalResources(w.p.Original)}, op.Original.ID) {
			delete(w.expected, r.ID)
		}
		if err = w.m.wait(ctx, "等待内核移除原分区", func(s inventory.Snapshot) (bool, error) {
			_, ok := s.Resource(op.Original.ID)
			return sourceFresh(s, "blocks") && !ok, nil
		}); err != nil {
			return err
		}
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
	}
	for _, op := range w.p.Operations {
		if op.Kind != "create" {
			continue
		}
		s, err := w.check(ctx, nil)
		if err != nil {
			return err
		}
		var free inventory.Resource
		for _, r := range editorSubtree(s, w.p.Parent.ID) {
			if r.Kind == "unallocated-range" {
				b, e := boundsFor(r, w.table.Sector)
				if e == nil && inside(op.Bounds, b) {
					free = r
					break
				}
			}
		}
		if free.ID == "" {
			return errors.New("EDITOR_FREE_RANGE_NOT_OBSERVED")
		}
		next, err := w.table.nextNumber()
		if err != nil || next != op.Number {
			return errors.New("EDITOR_PARTITION_SLOT_CHANGED")
		}
		if err = w.runTable(ctx, free, "--script", "--align", "none", w.p.Parent.CurrentPath, "unit", "s", "mkpart", "quickstart", "ext4", fmt.Sprint(op.Bounds.Start)+"s", fmt.Sprint(op.Bounds.End)+"s"); err != nil {
			return err
		}
		after, err := w.m.provider.GPT(ctx, w.p.Parent)
		if err != nil {
			return err
		}
		if err = w.table.Retained(after, []uint32{op.Number}); err != nil {
			return err
		}
		b, err := after.bounds(op.Number)
		if err != nil || b != op.Bounds {
			return errors.New("EDITOR_CREATED_RANGE_MISMATCH")
		}
		w.table = after
		createdUUID := gptUUID(after.entry(op.Number)[16:32])
		var observed inventory.Snapshot
		if err = w.m.wait(ctx, "等待真实新分区范围", func(s inventory.Snapshot) (bool, error) {
			for _, r := range s.Resources {
				if r.Kind != "partition" || len(r.Parents) != 1 || r.Parents[0] != w.p.Parent.ID {
					continue
				}
				b, e := boundsFor(r, w.table.Sector)
				if e == nil && b == op.Bounds {
					if r.CurrentPath != op.ExpectedPath || !strings.EqualFold(r.Identity.UUID, createdUUID) || !r.Identity.Reliable || r.ReadState != inventory.Fresh {
						return false, errors.New("EDITOR_CREATED_NODE_MISMATCH")
					}
					if r.Filesystem != "" && !(w.p.BeforeMBR != nil && r.Filesystem == "ext4") && !w.knownMBRResidual(s, op, r) && !w.knownReviewedResidual(s, op, r) && !w.knownDeletedExt4(s, op, r) {
						return false, errors.New("EDITOR_UNEXPECTED_SIGNATURE")
					}
					if fs, ok := filesystem(s, r); ok && !contains(op.OldUUIDs, fs.Identity.UUID) {
						return false, errors.New("EDITOR_UNEXPECTED_FILESYSTEM")
					}
					w.blocks[op.ID] = r
					observed = s
					return true, nil
				}
			}
			return false, nil
		}); err != nil {
			return err
		}
		w.capture(observed, w.blocks[op.ID].ID)
		if s, err = w.check(ctx, nil); err != nil {
			return err
		}
		// A new GPT node can expose the exact old MBR data signature at
		// its reused start. Clear only that signed residual before naming
		// or owner metadata; those effects keep the ordinary erase guard.
		block := w.blocks[op.ID]
		if w.p.BeforeMBR != nil && block.Filesystem != "" && block.Filesystem != "ext4" {
			_, block, err = w.clearMBRResidual(ctx, s, op, block)
			if err != nil {
				return err
			}
			w.blocks[op.ID] = block
		} else if op.Residual != nil && op.Residual.Filesystem == "btrfs" {
			_, block, err = w.clearBtrfsResidual(ctx, s, op, block)
			if err != nil {
				return err
			}
			w.blocks[op.ID] = block
		}
		if op.PartitionName != "" {
			if err = w.runMetadata(ctx, w.blocks[op.ID], "gpt-name", fmt.Sprint(op.Number), op.PartitionName); err != nil {
				return err
			}
			after, err = w.m.provider.GPT(ctx, w.p.Parent)
			if err != nil {
				return err
			}
			if err = w.table.Retained(after, []uint32{op.Number}); err != nil {
				return err
			}
			if string(w.table.entry(op.Number)[:56]) != string(after.entry(op.Number)[:56]) {
				return errors.New("EDITOR_NAME_CHANGED_OTHER_FIELDS")
			}
			parts, e := after.Partitions()
			if e != nil {
				return e
			}
			matched := false
			for _, part := range parts {
				if part.Number == op.Number && part.Name == op.PartitionName {
					matched = true
				}
			}
			if !matched {
				return errors.New("EDITOR_CREATED_NAME_MISMATCH")
			}
			w.table = after
			current := w.m.reader.Snapshot(ctx, true)
			w.capture(current, w.blocks[op.ID].ID)
			w.blocks[op.ID], _ = current.Resource(w.blocks[op.ID].ID)
		}
		if op.Owner != nil {
			if err = w.runTable(ctx, w.blocks[op.ID], "--script", w.p.Parent.CurrentPath, "set", fmt.Sprint(op.Number), "lvm", "on"); err != nil {
				return err
			}
			after, err = w.m.provider.GPT(ctx, w.p.Parent)
			if err != nil {
				return err
			}
			if err = w.table.Retained(after, []uint32{op.Number}); err != nil {
				return err
			}
			beforeEntry := w.table.entry(op.Number)
			afterEntry := after.entry(op.Number)
			if string(beforeEntry[16:]) != string(afterEntry[16:]) || gptUUID(afterEntry[:16]) != "e6d6d379-f507-44c2-a23c-238f2a3df928" {
				return errors.New("EDITOR_OWNER_TYPE_CHANGED_OTHER_FIELDS")
			}
			w.table = after
		}
	}
	_, err := w.check(ctx, nil)
	return err
}

func (w *editorRun) files(ctx context.Context) error {
	for _, op := range w.p.Operations {
		if op.Kind == "delete" || op.Kind == "gpt" || op.Kind == "release-whole" {
			continue
		}
		if op.Kind == "format" && op.Filesystem == "none" {
			if err := w.clearBtrfs(ctx, op); err != nil {
				return err
			}
			continue
		}
		if op.Purpose == "host-reserve" {
			s, err := w.check(ctx, nil)
			if err != nil {
				return err
			}
			block, ok := s.Resource(w.blocks[op.ID].ID)
			if !ok || block.Filesystem != "" || block.Details["pvUUID"] != "" || block.Details["holdersState"] != "fresh" || len(block.Mounts) != 0 || len(block.Consumers) != 0 || block.ReadState != inventory.Fresh {
				return errors.New("EDITOR_HOST_RESERVE_RESULT_MISMATCH: 预留分区未保持空白")
			}
			continue
		}
		s, err := w.check(ctx, nil)
		if err != nil {
			return err
		}
		if err = w.idle(ctx, s); err != nil {
			return err
		}
		block := w.blocks[op.ID]
		if op.Original != nil {
			block, _ = s.Resource(op.Original.ID)
		}
		if block.ID == "" {
			return errors.New("EDITOR_NODE_MISSING")
		}
		if w.p.BeforeMBR != nil && block.Filesystem != "" && block.Filesystem != "ext4" {
			s, block, err = w.clearMBRResidual(ctx, s, op, block)
			if err != nil {
				return err
			}
		}
		if op.Owner != nil {
			clearer, ok := w.m.provider.(interface {
				ClearHeader(context.Context, BlockIntent) error
			})
			if !ok {
				return errors.New("EDITOR_OWNER_CLEAR_UNAVAILABLE")
			}
			req := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
			if block.Filesystem == "exfat" || block.Filesystem == "ntfs" {
				req.Capabilities = append(req.Capabilities, "editor-data-erase")
			}
			check, e := writeguard.Evaluate(s, req, true)
			if e != nil {
				return e
			}
			if err = clearer.ClearHeader(ctx, BlockIntent{Source: block, Request: req, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: s.UsageRevision}); err != nil {
				return err
			}
		} else {
			if op.NoMount {
				policy, ok := w.m.provider.(editorMountPolicy)
				if !ok || w.m.mountName == nil {
					return errors.New("EDITOR_NOAUTO_UNAVAILABLE")
				}
				// Resolve the backend's actual naming rule only after the real
				// node exists. Persist before mkfs so even a partial filesystem
				// cannot be enabled by anonymous or legacy automatic mounting.
				target, e := w.m.mountName(ctx, block.CurrentPath)
				if e != nil {
					return e
				}
				if e = mountPath(target); e != nil {
					return e
				}
				if op.Filesystem == "ext4" {
					if e = policy.ConfigureMount(ctx, op.FSUUID, target, false); e != nil {
						return e
					}
					if e = policy.CheckFstabMode(ctx, op.FSUUID, target, false); e != nil {
						return e
					}
				} else {
					typedPolicy, typed := w.m.provider.(editorFilesystemMountPolicy)
					if !typed {
						return errors.New("EDITOR_FILESYSTEM_POLICY_UNAVAILABLE")
					}
					if e = typedPolicy.ConfigureFilesystemMount(ctx, op.FSUUID, target, false, op.Filesystem); e != nil {
						return e
					}
					if e = typedPolicy.CheckFilesystemFstabMode(ctx, op.FSUUID, target, false, op.Filesystem); e != nil {
						return e
					}
				}
				w.usage = append(w.usage, inventory.UUIDMountUsage(op.FSUUID, target))
				s, err = w.check(ctx, nil)
				if err != nil {
					return err
				}
			}
			if op.Filesystem == "ext4" {
				if block.Filesystem == "exfat" || block.Filesystem == "ntfs" {
					request := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"ext4", "editor-data-erase"}}
					check, e := writeguard.Evaluate(s, request, true)
					if e != nil {
						return e
					}
					args := []string{"-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1"}
					if !op.Ext4Journal {
						args = append(args, "-O", "^has_journal")
					}
					args = append(args, "-U", op.FSUUID, block.CurrentPath)
					if e = w.m.provider.RunBlock(ctx, "格式化为EXT4", "mkfs.ext4", BlockIntent{Source: block, Request: request, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: s.UsageRevision}, args...); e != nil {
						return e
					}
				} else {
					journal := op.Ext4Journal
					req, _, e := w.m.compile(ctx, s, []Draft{{Kind: "format-ext4", ResourceID: block.ID, MountPoint: op.MountPoint, FormatOnly: op.NoMount, Ext4Journal: &journal}}, true)
					if e != nil {
						return e
					}
					params, e := decodeParameters(execution.Plan{Request: req})
					if e != nil {
						return e
					}
					params.Operations[0].FSUUID = op.FSUUID
					steps, e := w.m.buildPhase(params, "format")
					if e != nil {
						return e
					}
					for _, step := range steps {
						if err = step.Run(ctx); err != nil {
							return err
						}
					}
				}
			} else {
				request := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"format:" + op.Filesystem}}
				if op.Filesystem == "exfat" || op.Filesystem == "ntfs" {
					request.Capabilities = append(request.Capabilities, "editor-format:"+op.Filesystem)
				}
				if block.Filesystem == "exfat" || block.Filesystem == "ntfs" {
					request.Capabilities = append(request.Capabilities, "editor-data-erase")
				}
				check, e := writeguard.Evaluate(s, request, true)
				if e != nil {
					return e
				}
				tool, args, e := editorFormatCommand(op, block.CurrentPath)
				if e != nil {
					return e
				}
				if e = w.m.provider.RunBlock(ctx, "格式化为"+strings.ToUpper(op.Filesystem), tool, BlockIntent{Source: block, Request: request, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: s.UsageRevision}, args...); e != nil {
					return e
				}
			}
		}
		current := w.m.reader.Snapshot(ctx, true)
		old := editorSubtree(s, block.ID)
		for _, r := range old {
			delete(w.expected, r.ID)
		}
		w.capture(current, block.ID)
		actual, ok := current.Resource(block.ID)
		if !ok {
			return errors.New("EDITOR_FORMAT_NODE_MISSING")
		}
		if op.Owner == nil {
			fs, ok := filesystem(current, actual)
			if !ok || fs.Filesystem != op.Filesystem || fs.Identity.UUID != op.FSUUID || !fs.Identity.Reliable || op.NoMount && (len(fs.Mounts) != 0 || len(actual.Mounts) != 0) {
				return errors.New("EDITOR_FORMAT_RESULT_MISMATCH")
			}
		} else if actual.Filesystem != "" {
			return errors.New("EDITOR_OWNER_HEADER_NOT_CLEARED")
		}
		w.blocks[op.ID] = actual
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
	}
	return nil
}

func (w *editorRun) clearBtrfs(ctx context.Context, op EditorOperation) error {
	if op.Original == nil || op.Original.Filesystem != "btrfs" || len(op.OldUUIDs) != 1 || !op.NoMount || op.FSUUID != "" {
		return errors.New("EDITOR_CLEAR_SCOPE_INVALID")
	}
	s, err := w.check(ctx, nil)
	if err != nil {
		return err
	}
	if err = w.idle(ctx, s); err != nil {
		return err
	}
	block, ok := s.Resource(op.Original.ID)
	fs, hasFS := filesystem(s, block)
	if !ok || !hasFS || block.Kind != "partition" || block.Filesystem != "btrfs" || fs.Filesystem != "btrfs" || !fs.Identity.Reliable || fs.Identity.UUID != op.OldUUIDs[0] || len(block.Mounts) != 0 || len(fs.Mounts) != 0 {
		return errors.New("EDITOR_CLEAR_SOURCE_CHANGED")
	}
	req := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: block.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return err
	}
	if err = w.m.provider.RunBlock(ctx, "清除 Btrfs 文件系统签名并保留分区", "clear-btrfs", BlockIntent{Source: block, Request: req, Fingerprint: check.Fingerprint, GPTDigest: w.table.Digest, UsageRevision: s.UsageRevision, ClearFilesystemUUID: fs.Identity.UUID}); err != nil {
		return err
	}
	var current inventory.Snapshot
	err = w.m.wait(ctx, "核对分区已保留且文件系统签名已清除", func(actual inventory.Snapshot) (bool, error) {
		part, exists := actual.Resource(block.ID)
		if !sourceFresh(actual, "blocks") || !exists || part.Identity != block.Identity || part.CurrentPath != block.CurrentPath || part.Extent == nil || block.Extent == nil || *part.Extent != *block.Extent {
			return false, errors.New("EDITOR_CLEAR_PARTITION_CHANGED")
		}
		_, stillFS := filesystem(actual, part)
		if part.Filesystem != "" || stillFS {
			return false, nil
		}
		current = actual
		return true, nil
	})
	if err != nil {
		return err
	}
	for _, resource := range editorSubtree(s, block.ID) {
		delete(w.expected, resource.ID)
	}
	w.capture(current, block.ID)
	_, err = w.check(ctx, nil)
	return err
}

func (w *editorRun) owners(ctx context.Context, session string) error {
	for _, op := range w.p.Operations {
		if op.Owner == nil {
			continue
		}
		s, err := w.check(ctx, nil)
		if err != nil {
			return err
		}
		if err = w.idle(ctx, s); err != nil {
			return err
		}
		if w.m.editorOwners == nil {
			return errors.New("EDITOR_OWNER_UNAVAILABLE")
		}
		block := w.blocks[op.ID]
		if err = w.m.editorOwners.PrepareEditorUse(ctx, s, block, *op.Owner, session); err != nil {
			return err
		}
		current := w.m.reader.Snapshot(ctx, true)
		for _, r := range editorSubtree(s, block.ID) {
			delete(w.expected, r.ID)
		}
		w.capture(current, block.ID)
		if w.preparedOwners == nil {
			w.preparedOwners = map[string]bool{}
		}
		w.preparedOwners[block.ID] = true
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
	}
	return nil
}
func (w *editorRun) mounts(ctx context.Context) error {
	for _, op := range w.p.Operations {
		if op.Kind == "delete" || op.Kind == "gpt" || op.Kind == "release-whole" || op.Owner != nil || op.NoMount || op.Purpose == "host-reserve" {
			continue
		}
		s, err := w.check(ctx, nil)
		if err != nil {
			return err
		}
		block := w.blocks[op.ID]
		if op.Filesystem != "ext4" {
			mounter, ok := w.m.provider.(editorFilesystemMounter)
			if !ok {
				return errors.New("EDITOR_FILESYSTEM_MOUNT_UNAVAILABLE")
			}
			fs, ok := filesystem(s, block)
			if !ok || fs.Filesystem != op.Filesystem || fs.Identity.UUID != op.FSUUID || !fs.Identity.Reliable {
				return errors.New("EDITOR_FILESYSTEM_CHANGED_BEFORE_MOUNT")
			}
			if err = w.m.provider.CheckMount(ctx, MountIntent{UUID: op.FSUUID, Source: block.CurrentPath, Target: op.MountPoint, ReplacedUUIDs: op.OldUUIDs}); err != nil {
				return err
			}
			if err = mounter.MountEditorFilesystem(ctx, block, op.MountPoint, op.Filesystem); err != nil {
				return err
			}
			policy, ok := w.m.provider.(editorFilesystemMountPolicy)
			if !ok {
				return errors.New("EDITOR_FILESYSTEM_POLICY_UNAVAILABLE")
			}
			automatic := op.AutoMount == nil || *op.AutoMount
			if err = policy.ConfigureFilesystemMount(ctx, op.FSUUID, op.MountPoint, automatic, op.Filesystem); err != nil {
				return err
			}
			if err = policy.CheckFilesystemFstabMode(ctx, op.FSUUID, op.MountPoint, automatic, op.Filesystem); err != nil {
				return err
			}
			w.usage = append(w.usage, inventory.UUIDMountUsage(op.FSUUID, op.MountPoint))
			current := w.m.reader.Snapshot(ctx, true)
			for _, r := range editorSubtree(s, block.ID) {
				delete(w.expected, r.ID)
			}
			w.capture(current, block.ID)
			if _, err = w.check(ctx, nil); err != nil {
				return err
			}
			continue
		}
		req, _, err := w.m.compile(ctx, s, []Draft{{Kind: "mount-existing-ext4", ResourceID: block.ID, MountPoint: op.MountPoint, AutoMount: op.AutoMount}}, true)
		if err != nil {
			return err
		}
		params, err := decodeParameters(execution.Plan{Request: req})
		if err != nil {
			return err
		}
		if params.Operations[0].FSUUID != op.FSUUID {
			return errors.New("EDITOR_FILESYSTEM_CHANGED_BEFORE_MOUNT")
		}
		steps, err := w.m.build(params)
		if err != nil {
			return err
		}
		for _, step := range steps {
			if err = step.Run(ctx); err != nil {
				return err
			}
		}
		w.usage = append(w.usage, inventory.UUIDMountUsage(op.FSUUID, op.MountPoint))
		current := w.m.reader.Snapshot(ctx, true)
		for _, r := range editorSubtree(s, block.ID) {
			delete(w.expected, r.ID)
		}
		w.capture(current, block.ID)
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
	}
	return nil
}

func (m *Service) ApplyEditor(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool, session string) (execution.Task, error) {
	var p EditorParameters
	if plan.Request.Action != "ordinary-editor-layout" || json.Unmarshal(plan.Request.Parameters, &p) != nil || len(p.Operations) == 0 || len(p.Operations) > editorOperationLimit {
		return execution.Task{}, errors.New("EDITOR_PLAN_INVALID")
	}
	if p.Scope.RangeID != "" {
		source, ok := resourceIn(originalResources(p.Original), p.Scope.RangeID)
		if !ok {
			return execution.Task{}, errors.New("EDITOR_SCOPE_REVIEW_REQUIRED")
		}
		if _, err := boundsFor(source, p.Before.Sector); err != nil {
			return execution.Task{}, errors.New("EDITOR_SCOPE_REVIEW_REQUIRED: 范围证明已更新，请重新核对方案")
		}
	}
	for _, r := range p.Original {
		if len(r.Fact) != 64 {
			return execution.Task{}, errors.New("EDITOR_FACT_REVIEW_REQUIRED: 来源核对规则已更新，请重新核对方案")
		}
	}
	for _, op := range p.Operations {
		if op.Kind == "create" && (op.AlignmentMiB != 4 || op.Number == 0 || op.Number > editorPartitionLimit) {
			return execution.Task{}, errors.New("EDITOR_ALIGNMENT_UNSUPPORTED: 对齐规则已更新，请重新核对方案")
		}
		if (len(op.OldUUIDs) > 0 || op.Kind != "delete" && op.Owner == nil && op.NoMount) && !contains(plan.Request.Capabilities, "persistent-mount") {
			return execution.Task{}, errors.New("EDITOR_POLICY_REVIEW_REQUIRED: 自动挂载保护已更新，请重新核对方案")
		}
	}
	if !acknowledged || typed != editorConfirmation(p) {
		return execution.Task{}, errors.New("CONFIRMATION_REQUIRED: 请核对全部修改并输入硬盘名称")
	}
	p.Before.Entries = p.BeforeEntries
	if p.BeforeMBR != nil {
		if err := validateSignedMBRLayout(p, plan.Request); err != nil {
			return execution.Task{}, err
		}
		p.TargetGPT.Entries = make([]byte, 16384)
	} else if p.Scope.RebuildGPT || p.TargetGPT != nil || plan.Request.MBRRebuild != nil {
		return execution.Task{}, errors.New("MBR_PLAN_REVIEW_REQUIRED")
	}
	if p.Scope.LegacyWholeDevice {
		if p.LegacyWholeDevice == nil || plan.Request.WholeDeviceReplacement == nil || digest(p.LegacyWholeDevice) != digest(plan.Request.WholeDeviceReplacement) {
			return execution.Task{}, errors.New("LEGACY_WHOLE_DEVICE_REVIEW_REQUIRED: 旧布局迁移证明已更新，请重新核对方案")
		}
	} else if p.LegacyWholeDevice != nil || plan.Request.WholeDeviceReplacement != nil {
		return execution.Task{}, errors.New("LEGACY_WHOLE_DEVICE_REVIEW_REQUIRED")
	}
	step := execution.Step{Name: "应用已确认的整份硬盘调整方案", Run: func(ctx context.Context) error {
		coordinator, ok := m.provider.(editorCoordinator)
		if !ok {
			return errors.New("EDITOR_HOTPLUG_UNAVAILABLE")
		}
		names := []string{filepath.Base(p.Parent.CurrentPath)}
		for _, r := range p.Original {
			if r.Kind == "partition" {
				names = append(names, filepath.Base(r.CurrentPath))
			}
		}
		for _, op := range p.Operations {
			names = append(names, filepath.Base(op.ExpectedPath))
		}
		sort.Strings(names)
		// A replacement mentions the same kernel name as original, deletion
		// and creation. The hotplug lease protects a set, not operation count.
		unique := names[:0]
		for _, name := range names {
			if len(unique) == 0 || unique[len(unique)-1] != name {
				unique = append(unique, name)
			}
		}
		ctx, release, err := coordinator.BeginEditor(ctx, unique)
		if err != nil {
			return err
		}
		defer release()
		w := &editorRun{m: m, p: p, table: p.Before, expected: map[string]string{}, blocks: map[string]inventory.Resource{}, usage: append([]inventory.UsageFact(nil), p.Usage...)}
		if p.BeforeMBR != nil {
			w.table = *p.TargetGPT
			copy := *p.BeforeMBR
			w.mbr = &copy
		}
		for _, r := range p.Original {
			if r.Kind != "unallocated-range" {
				w.expected[r.ID] = r.Fact
			}
		}
		s, err := w.check(ctx, nil)
		if err != nil {
			return err
		}
		if err = w.idle(ctx, s); err != nil {
			return err
		}
		// No fstab policy or partition-table mutation is allowed until the
		// reviewed residual filesystem evidence has been re-read under the
		// editor's hotplug lease.
		if err = w.verifyResiduals(ctx); err != nil {
			return err
		}
		for _, op := range p.Operations {
			if op.Kind != "delete" && op.Owner == nil && op.NoMount {
				policy, ok := m.provider.(editorMountPolicy)
				if !ok || m.mountName == nil {
					return errors.New("EDITOR_NOAUTO_UNAVAILABLE")
				}
				// Recheck after final acceptance and before the first table
				// write; ConfigureMount checks again before each format.
				if err = policy.CheckNoPendingFstab(ctx); err != nil {
					return err
				}
				break
			}
		}
		protectedUUIDs := map[string]bool{}
		for _, op := range p.Operations {
			if len(op.OldUUIDs) == 0 {
				continue
			}
			policy, ok := m.provider.(editorMountPolicy)
			if !ok || m.mountName == nil {
				return errors.New("EDITOR_NOAUTO_UNAVAILABLE")
			}
			// A create may deliberately cover a reviewed residual filesystem.
			// Protect that old UUID before mkpart exposes it to udev, using the
			// future partition path as its stable no-auto-mount target.
			source := op.ExpectedPath
			if op.Original != nil {
				source = op.Original.CurrentPath
			}
			target, e := m.mountName(ctx, source)
			if e != nil {
				return e
			}
			target = strings.TrimSpace(target)
			if e = mountPath(target); e != nil {
				return e
			}
			for _, uuid := range op.OldUUIDs {
				identity := strings.ToLower(uuid)
				if protectedUUIDs[identity] {
					continue
				}
				var created bool
				if (p.BeforeMBR != nil || op.Filesystem == "none") && op.Original != nil {
					dataPolicy, ok := m.provider.(editorDataMountPolicy)
					if !ok {
						return errors.New("EDITOR_NOAUTO_UNAVAILABLE")
					}
					created, e = dataPolicy.EnsureNoAutoMountFilesystem(ctx, uuid, target, op.Original.Filesystem)
				} else {
					created, e = policy.EnsureNoAutoMount(ctx, uuid, target)
				}
				if e != nil {
					return e
				}
				if created {
					w.usage = append(w.usage, inventory.UUIDMountUsage(uuid, target))
				}
				protectedUUIDs[identity] = true
			}
		}
		if _, err = w.check(ctx, nil); err != nil {
			return err
		}
		if err = lease.Run(ctx, "完成全部分区变更并核对实际范围", func() error { return w.tables(ctx) }); err != nil {
			return err
		}
		if err = lease.Run(ctx, "完成全部文件系统准备", func() error { return w.files(ctx) }); err != nil {
			return err
		}
		if err = lease.Run(ctx, "交接所选应用与主机用途", func() error { return w.owners(ctx, session) }); err != nil {
			return err
		}
		return lease.Run(ctx, "核对文件系统与所选挂载结果", func() error { return w.mounts(ctx) })
	}}
	return m.tasks.Submit(ctx, plan, key, allowed, []execution.Step{step, m.tasks.VerificationStep(plan.Check)})
}
