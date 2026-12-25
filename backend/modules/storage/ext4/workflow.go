package ext4

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type operationState struct {
	op     Operation
	block  inventory.Resource
	before GPT
}

func (m *Service) currentParent(ctx context.Context, op Operation) (inventory.Snapshot, error) {
	snapshot := m.reader.Snapshot(ctx, true)
	if op.UsageRevision != "" && snapshot.UsageRevision != op.UsageRevision {
		return snapshot, errors.New("LAYOUT_USAGE_CHANGED")
	}
	parent, ok := snapshot.Resource(op.Parent.ID)
	if !ok || (!parent.Identity.Reliable && op.FilesystemBinding == nil) || parent.Identity.Key != op.Parent.Identity.Key || parent.CurrentPath != op.Parent.CurrentPath {
		return snapshot, errors.New("SOURCE_CHANGED: 原物理来源已改变")
	}
	if op.FilesystemBinding != nil {
		binding, err := operationFilesystemBinding(snapshot, op)
		if err != nil {
			return snapshot, err
		}
		if binding != *op.FilesystemBinding {
			return snapshot, errors.New("FILESYSTEM_SOURCE_CHANGED")
		}
	}
	if op.EditorMBR != nil {
		probe, ok := m.provider.(mbrReader)
		if !ok || op.Kind != "unmount" {
			return snapshot, errors.New("MBR_UNMOUNT_SCOPE_INVALID")
		}
		table, err := probe.MBR(ctx, parent)
		if err != nil || table.Digest != op.EditorMBR.Digest {
			return snapshot, errors.New("MBR_SOURCE_CHANGED")
		}
		if _, err = checkMBRRebuild(snapshot, parent, table, true); err != nil {
			return snapshot, err
		}
	}
	bytes, sector, err := geometry(parent)
	expected, e := quantity(op.Parent.Capacity.BlockBytes)
	if err != nil || e != nil || bytes != expected || sector != op.Sector || parent.ReadState != inventory.Fresh || parent.ReadOnly {
		return snapshot, errors.New("SOURCE_CHANGED: 来源容量、扇区或可写状态改变")
	}
	if parent.Owner == "incus" || parent.Owner != op.Parent.Owner {
		return snapshot, errors.New("OWNER_CHANGED: 来源归属变化")
	}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		if !sourceFresh(snapshot, id) {
			return snapshot, errors.New("SOURCE_UNKNOWN: " + id)
		}
	}
	return snapshot, nil
}
func (m *Service) checkInitial(ctx context.Context, op Operation) error {
	snapshot, err := m.currentParent(ctx, op)
	if err != nil {
		return err
	}
	if err := m.checkMountPolicy(ctx, op.AutoMount, op.Kind != "unmount" && op.Kind != "delete-unused-partition" && op.MountPoint != "", hasApps(snapshot, op.Resource)); err != nil {
		return err
	}
	r, ok := snapshot.Resource(op.Resource.ID)
	if !ok || r.Revision != op.Resource.Revision || r.CurrentPath != op.Resource.CurrentPath {
		return errors.New("PLAN_CHANGED: 目标身份、布局或范围已改变")
	}
	check, err := writeguard.Evaluate(snapshot, ordinaryGuard(op), true)
	if err != nil {
		return err
	}
	if check.Fingerprint != op.ScopeFingerprint {
		return errors.New("OPERATION_SCOPE_CHANGED: 已确认对象或使用状态变化")
	}
	if op.GPTDigest != "" {
		table, err := m.provider.GPT(ctx, op.Parent)
		if err != nil {
			return err
		}
		if table.Digest != op.GPTDigest {
			return errors.New("GPT_CHANGED: 分区表已改变，请重新预检")
		}
	}
	if op.Kind != "unmount" && op.Kind != "unmount-filesystem" && op.MountPoint != "" {
		if err := writeguard.ValidateMountDestination(snapshot, r.CurrentPath, op.MountPoint); err != nil {
			return err
		}
		fs, hasFS := filesystem(snapshot, r)
		return m.provider.CheckMount(ctx, MountIntent{UUID: op.FSUUID, Source: plannedSource(op), Target: op.MountPoint, ReplacedUUIDs: op.OldUUIDs, Mounted: hasFS && len(fs.Mounts) == 1 && fs.Mounts[0] == op.MountPoint, RestoreOnly: hasApps(snapshot, r)})
	}
	return nil
}
func (m *Service) wait(ctx context.Context, description string, match func(inventory.Snapshot) (bool, error)) error {
	deadline := time.Now().Add(15 * time.Second)
	for {
		snapshot := m.reader.Snapshot(ctx, true)
		done, err := match(snapshot)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("FACT_TIMEOUT: %s；保留当前状态，不重放写命令", description)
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
func (m *Service) build(p Parameters) ([]execution.Step, error) {
	if p.MBRPreparation != nil {
		if err := validateMBRUnmount(p); err != nil {
			return nil, err
		}
		steps, err := m.buildPhase(p, "all")
		if err != nil {
			return nil, err
		}
		return append([]execution.Step{{Name: "核对MBR整盘实际卸载准备范围", Run: func(ctx context.Context) error {
			_, resources, _, err := m.editorScope(ctx, m.reader.Snapshot(ctx, true), *p.MBRPreparation)
			if err != nil {
				return err
			}
			return m.editorIdle(ctx, resources, true)
		}}}, steps...), nil
	}
	if p.EditorPreparation != nil {
		return m.buildEditorUnmount(p)
	}
	return m.buildPhase(p, "all")
}

// The composed editor reuses these verified file phases after all table edits.
// Legacy independent operations retain their existing all-phase ordering.
func (m *Service) buildPhase(p Parameters, phase string) ([]execution.Step, error) {
	if len(p.Operations) == 0 || len(p.Operations) > 16 {
		return nil, errors.New("INVALID_OPERATIONS")
	}
	states := make([]*operationState, 0, len(p.Operations))
	for _, op := range p.Operations {
		if !strings.HasPrefix(op.Parent.CurrentPath, "/dev/") || !strings.HasPrefix(op.Resource.CurrentPath, "/dev/") || op.Sector != 512 && op.Sector != 4096 || op.Bounds.End < op.Bounds.Start {
			return nil, errors.New("INVALID_SIGNED_GEOMETRY")
		}
		states = append(states, &operationState{op: op, block: op.Resource})
	}
	steps := []execution.Step{{Name: "重新核对整份计划、来源及挂载位置", Run: func(ctx context.Context) error {
		for _, state := range states {
			if err := m.checkInitial(ctx, state.op); err != nil {
				return err
			}
		}
		return nil
	}}}
	add := func(name string, run func(context.Context) error) {
		steps = append(steps, execution.Step{Name: name, Run: run})
	}
	for _, state := range states {
		state := state
		op := state.op
		label := op.Resource.Name + " · "
		if op.Kind == "unmount" || op.Kind == "unmount-filesystem" {
			add(label+"卸载文件系统（保留开机配置）", func(ctx context.Context) error {
				if err := m.checkInitial(ctx, op); err != nil {
					return err
				}
				if op.FilesystemBinding != nil {
					return m.provider.UnmountFilesystem(ctx, op.Resource, op.MountPoint, *op.FilesystemBinding)
				}
				return m.provider.Unmount(ctx, op.MountPoint)
			})
			add(label+"核实实际卸载结果", func(ctx context.Context) error {
				return m.wait(ctx, "等待实际卸载", func(s inventory.Snapshot) (bool, error) {
					if !sourceFresh(s, "mounts") {
						return false, errors.New("MOUNT_READ_FAILED")
					}
					if op.FilesystemBinding != nil {
						if err := verifyFilesystemInstance(s, op); err != nil {
							return false, err
						}
					}
					for _, r := range s.Resources {
						for _, path := range r.Mounts {
							if path == op.MountPoint {
								return false, nil
							}
						}
					}
					return true, nil
				})
			})
			continue
		}
		if op.Kind != "mount-existing-ext4" && op.Kind != "mount-existing-filesystem" && len(op.OldUUIDs) > 0 {
			add(label+"停用将被替换的UUID开机挂载项", func(ctx context.Context) error {
				if err := m.checkInitial(ctx, op); err != nil {
					return err
				}
				for _, uuid := range op.OldUUIDs {
					if err := m.provider.Fstab(ctx, uuid, "", false); err != nil {
						return err
					}
				}
				return nil
			})
		}
		if op.Kind == "prepare-ext4-disk" {
			add(label+"新建GPT分区表（整盘布局清空）", func(ctx context.Context) error {
				if err := m.checkInitial(ctx, op); err != nil {
					return err
				}
				return m.partitionCommand(ctx, op, "创建GPT分区表", "", "--script", op.Parent.CurrentPath, "mklabel", "gpt")
			})
		}
		if op.Kind == "prepare-ext4-disk" || op.Kind == "create-ext4-in-range" || op.Kind == "delete-unused-partition" {
			add(label+"核对GPT主备表和保留范围", func(ctx context.Context) error {
				if _, err := m.currentParent(ctx, op); err != nil {
					return err
				}
				table, err := m.provider.GPT(ctx, op.Parent)
				if err != nil {
					return err
				}
				if op.GPTDigest != "" && op.GPTDigest != table.Digest {
					return errors.New("GPT_CHANGED")
				}
				if op.Kind == "prepare-ext4-disk" {
					for number := uint32(1); number <= table.Count; number++ {
						if !emptyEntry(table.entry(number)) {
							return errors.New("UNEXPECTED_PARTITION_AFTER_LABEL")
						}
					}
				}
				state.before = table
				return nil
			})
			if op.Kind == "delete-unused-partition" {
				add(label+"删除已确认分区记录", func(ctx context.Context) error {
					if err := m.checkInitial(ctx, op); err != nil {
						return err
					}
					return m.partitionCommand(ctx, op, "删除分区记录", op.GPTDigest, "--script", op.Parent.CurrentPath, "rm", strconv.FormatUint(uint64(op.Number), 10))
				})
				add(label+"核实删除与其他分区保持", func(ctx context.Context) error {
					after, err := m.provider.GPT(ctx, op.Parent)
					if err != nil {
						return err
					}
					if err := state.before.preserved(after, op.Number); err != nil {
						return err
					}
					if !emptyEntry(after.entry(op.Number)) {
						return errors.New("PARTITION_DELETE_NOT_OBSERVED")
					}
					return m.wait(ctx, "等待内核移除分区节点", func(s inventory.Snapshot) (bool, error) {
						_, exists := s.Resource(op.Resource.ID)
						return sourceFresh(s, "blocks") && !exists, nil
					})
				})
				continue
			}
			add(label+"只在选定范围创建普通分区", func(ctx context.Context) error {
				if _, err := m.currentParent(ctx, op); err != nil {
					return err
				}
				table, err := m.provider.GPT(ctx, op.Parent)
				if err != nil {
					return err
				}
				if table.Digest != state.before.Digest {
					return errors.New("GPT_CHANGED")
				}
				next, err := table.nextNumber()
				if err != nil || next != op.Number {
					return errors.New("PARTITION_SLOT_CHANGED")
				}
				if op.Bounds.Start < table.First || op.Bounds.End > table.Last {
					return errors.New("RANGE_CHANGED")
				}
				clearer, ok := m.provider.(interface {
					ClearLayoutRange(context.Context, LayoutRangeClear) error
				})
				if !ok {
					return errors.New("LAYOUT_RANGE_CLEAR_UNAVAILABLE")
				}
				if err = clearer.ClearLayoutRange(ctx, LayoutRangeClear{Disk: op.Parent, Bounds: op.Bounds, GPTDigest: table.Digest, OldUUIDs: op.OldUUIDs, Action: "ordinary-layout"}); err != nil {
					return err
				}
				return m.partitionCommand(ctx, op, "创建指定扇区分区", state.before.Digest, "--script", "--align", "none", op.Parent.CurrentPath, "unit", "s", "mkpart", "quickstart", "ext4", fmt.Sprint(op.Bounds.Start)+"s", fmt.Sprint(op.Bounds.End)+"s")
			})
			add(label+"核对实际新分区与所有旁分区", func(ctx context.Context) error {
				after, err := m.provider.GPT(ctx, op.Parent)
				if err != nil {
					return err
				}
				if err = state.before.preserved(after, op.Number); err != nil {
					return err
				}
				bounds, err := after.bounds(op.Number)
				if err != nil || bounds != op.Bounds {
					return errors.New("CREATED_RANGE_MISMATCH")
				}
				return m.wait(ctx, "等待真实分区节点", func(s inventory.Snapshot) (bool, error) {
					for _, r := range s.Resources {
						if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == op.Parent.ID {
							bounds, err := boundsFor(r, op.Sector)
							if err == nil && bounds == op.Bounds && r.Identity.Reliable && r.ReadState == inventory.Fresh {
								state.block = r
								return true, nil
							}
						}
					}
					return false, nil
				})
			})
		}
		if op.Kind != "mount-existing-ext4" && op.Kind != "mount-existing-filesystem" {
			add(label+"格式化已确认文件区为EXT4", func(ctx context.Context) error {
				snapshot, err := m.currentParent(ctx, op)
				if err != nil {
					return err
				}
				current, ok := snapshot.Resource(state.block.ID)
				if !ok || current.Identity.Key != state.block.Identity.Key || current.CurrentPath != state.block.CurrentPath {
					return errors.New("PARTITION_CHANGED")
				}
				verifiedGPTDigest := ""
				if current.Kind == "partition" {
					actual, err := boundsFor(current, op.Sector)
					if err != nil || actual != op.Bounds {
						return errors.New("PARTITION_RANGE_CHANGED")
					}
					if err := validateSiblingRanges(snapshot, op.Parent, current.ID, op.Bounds, op.Sector); err != nil {
						return err
					}
					if op.GPTDigest != "" || state.before.Digest != "" {
						table, err := m.provider.GPT(ctx, op.Parent)
						if err != nil {
							return err
						}
						bounds, err := table.bounds(op.Number)
						if err != nil || bounds != op.Bounds {
							return errors.New("GPT_RANGE_CHANGED")
						}
						verifiedGPTDigest = table.Digest
						if op.Kind == "format-ext4" && table.Digest != op.GPTDigest {
							return errors.New("GPT_CHANGED")
						}
						if op.Kind != "format-ext4" {
							if err = state.before.preserved(table, op.Number); err != nil {
								return err
							}
						}
					}
				}
				fs, hasFS := filesystem(snapshot, current)
				if op.Kind == "format-ext4" {
					if current.Filesystem != op.Resource.Filesystem {
						return errors.New("FILESYSTEM_CHANGED")
					}
					if len(op.OldUUIDs) > 0 && (!hasFS || !contains(op.OldUUIDs, fs.Identity.UUID)) {
						return errors.New("FILESYSTEM_CHANGED")
					}
				} else if current.Filesystem != "" || hasFS {
					return errors.New("UNEXPECTED_FILESYSTEM: 新分区出现未确认文件系统，暂停格式化")
				}

				request := ordinaryGuard(op)
				request.Targets = []writeguard.Target{{ID: current.ID, Mode: "erase"}}
				check, err := writeguard.Evaluate(snapshot, request, true)
				if err != nil {
					return err
				}
				args := []string{"-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1"}
				if !op.Ext4Journal {
					args = append(args, "-O", "^has_journal")
				}
				args = append(args, "-U", op.FSUUID, state.block.CurrentPath)
				return m.provider.RunBlock(ctx, "EXT4格式化", "mkfs.ext4", BlockIntent{Source: current, Request: request, Fingerprint: check.Fingerprint, GPTDigest: verifiedGPTDigest, UsageRevision: op.UsageRevision}, args...)
			})
		}
		expectedFilesystem := "ext4"
		if op.Kind == "mount-existing-filesystem" {
			expectedFilesystem = op.FilesystemBinding.Filesystem
		}
		add(label+"核实文件系统类型与预期UUID", func(ctx context.Context) error {
			return m.wait(ctx, "等待真实文件系统 UUID", func(s inventory.Snapshot) (bool, error) {
				block, ok := s.Resource(state.block.ID)
				if !ok {
					return false, nil
				}
				fs, ok := filesystem(s, block)
				if !ok || fs.Filesystem != expectedFilesystem || !strings.EqualFold(fs.Identity.UUID, op.FSUUID) {
					return false, nil
				}
				if op.FilesystemBinding != nil {
					if err := verifyFilesystemInstance(s, op); err != nil {
						return false, err
					}
				} else if !fs.Identity.Reliable {
					return false, errors.New("FILESYSTEM_IDENTITY_AMBIGUOUS")
				}
				state.block = block
				return fs.ReadState == inventory.Fresh, nil
			})
		})
		if phase == "format" || op.MountPoint == "" {
			continue
		}
		add(label+"挂载并验证真实文件系统", func(ctx context.Context) error {
			snapshot, err := m.currentParent(ctx, op)
			if err != nil {
				return err
			}
			if err = writeguard.ValidateMountDestination(snapshot, state.block.CurrentPath, op.MountPoint); err != nil {
				return err
			}
			guard := writeguard.Request{Action: ordinaryAction(op), Targets: []writeguard.Target{{ID: state.block.ID, Mode: "mount"}}, Capabilities: []string{"mount"}}
			if op.Kind == "mount-existing-filesystem" {
				guard.Capabilities = append(guard.Capabilities, "mount:"+op.FilesystemBinding.Filesystem)
			}
			if op.FilesystemBinding != nil {
				guard.MountBindings = map[string]writeguard.FilesystemBinding{state.block.ID: *op.FilesystemBinding}
			}
			if _, err = writeguard.Evaluate(snapshot, guard, true); err != nil {
				return err
			}
			fs, ok := filesystem(snapshot, state.block)
			if !ok || fs.Identity.UUID != op.FSUUID || (!fs.Identity.Reliable && op.FilesystemBinding == nil) {
				return errors.New("FILESYSTEM_CHANGED")
			}
			if len(fs.Mounts) > 0 {
				if len(fs.Mounts) == 1 && fs.Mounts[0] == op.MountPoint {
					return nil
				}
				return errors.New("MOUNT_POSITION_CHANGED")
			}
			if err = m.provider.CheckMount(ctx, MountIntent{UUID: op.FSUUID, Source: state.block.CurrentPath, Target: op.MountPoint, ReplacedUUIDs: op.OldUUIDs, Mounted: false, RestoreOnly: hasApps(snapshot, state.block)}); err != nil {
				return err
			}
			if op.Kind == "mount-existing-filesystem" {
				mounter, ok := m.provider.(existingFilesystemMounter)
				if !ok {
					return errors.New("FILESYSTEM_MOUNT_UNAVAILABLE")
				}
				return mounter.MountExistingFilesystem(ctx, state.block, op.MountPoint, *op.FilesystemBinding)
			}
			if op.FilesystemBinding != nil {
				return m.provider.MountFilesystem(ctx, state.block, op.MountPoint, *op.FilesystemBinding)
			}
			return m.provider.Mount(ctx, state.block, op.MountPoint)
		})
		policyLabel := label + "按UUID保存并核对开机挂载"
		if op.AutoMount != nil && !*op.AutoMount {
			policyLabel = label + "按UUID保存并核对仅本次挂载"
		}
		add(policyLabel, func(ctx context.Context) error {
			if err := m.wait(ctx, "核对实际挂载", func(s inventory.Snapshot) (bool, error) {
				if op.FilesystemBinding != nil {
					if err := verifyFilesystemInstance(s, op); err != nil {
						return false, err
					}
				}
				fs, ok := filesystem(s, state.block)
				if !ok || fs.Identity.UUID != op.FSUUID {
					return false, errors.New("FILESYSTEM_CHANGED")
				}
				for _, path := range fs.Mounts {
					if path == op.MountPoint {
						return fs.ReadState == inventory.Fresh, nil
					}
				}
				return false, nil
			}); err != nil {
				return err
			}
			if op.Kind == "mount-existing-filesystem" {
				policy, ok := m.provider.(editorFilesystemMountPolicy)
				if !ok {
					return errors.New("FILESYSTEM_POLICY_UNAVAILABLE")
				}
				automatic := op.AutoMount == nil || *op.AutoMount
				if err := policy.ConfigureFilesystemMount(ctx, op.FSUUID, op.MountPoint, automatic, op.FilesystemBinding.Filesystem); err != nil {
					return err
				}
				return policy.CheckFilesystemFstabMode(ctx, op.FSUUID, op.MountPoint, automatic, op.FilesystemBinding.Filesystem)
			}
			return m.saveMountPolicy(ctx, op.FSUUID, op.MountPoint, op.AutoMount)
		})
	}
	if len(steps) > 63 {
		return nil, errors.New("PLAN_STEP_BUDGET: 本计划步骤过多，请减少独立操作数量后重新核对")
	}
	return steps, nil
}

func (m *Service) partitionCommand(ctx context.Context, op Operation, phase, expectedGPT string, args ...string) error {
	snapshot, err := m.currentParent(ctx, op)
	if err != nil {
		return err
	}
	current, ok := snapshot.Resource(op.Parent.ID)
	if !ok {
		return errors.New("SOURCE_MISSING")
	}
	request := ordinaryGuard(op)
	check, err := writeguard.Evaluate(snapshot, request, true)
	if err != nil {
		return err
	}
	// Only our verified empty new GPT is an intentional transition from the
	// original whole-disk layout. Other operations retain the signed scope.
	if !(op.Kind == "prepare-ext4-disk" && expectedGPT != "") && check.Fingerprint != op.ScopeFingerprint {
		return errors.New("OPERATION_SCOPE_CHANGED")
	}
	return m.provider.RunBlock(ctx, phase, "parted", BlockIntent{Source: current, Request: request, Fingerprint: check.Fingerprint, GPTDigest: expectedGPT}, args...)
}

func ordinaryAction(op Operation) string {
	if dataMountKind(op.Kind) {
		return "ordinary-filesystem"
	}
	return "ordinary-ext4"
}

func ordinaryGuard(op Operation) writeguard.Request {
	mode := "erase"
	if op.Kind == "mount-existing-ext4" || op.Kind == "mount-existing-filesystem" {
		mode = "mount"
	}
	if op.Kind == "unmount" || op.Kind == "unmount-filesystem" {
		mode = "unmount"
	}
	caps := []string{}
	if op.Kind != "delete-unused-partition" && op.Kind != "unmount" && op.Kind != "unmount-filesystem" && op.Kind != "mount-existing-ext4" && op.Kind != "mount-existing-filesystem" {
		caps = append(caps, "ext4")
	}
	if op.Kind == "prepare-ext4-disk" || op.Kind == "create-ext4-in-range" || op.Kind == "delete-unused-partition" {
		caps = append(caps, "partition")
	}
	if op.MountPoint != "" {
		caps = append(caps, "mount")
		if op.EditorMBR == nil && !dataMountKind(op.Kind) {
			caps = append(caps, "ext4-mount")
		}
	}
	if op.Kind == "mount-existing-filesystem" {
		caps = append(caps, "mount:"+op.FilesystemBinding.Filesystem)
	}
	if op.Kind != "unmount" && op.Kind != "unmount-filesystem" && op.MountPoint != "" {
		caps = append(caps, "persistent-mount")
	}
	request := writeguard.Request{Action: ordinaryAction(op), Targets: []writeguard.Target{{ID: op.Resource.ID, Mode: mode}}, Capabilities: caps}
	request.MBRRebuild = op.EditorMBR
	if op.FilesystemBinding != nil {
		request.MountBindings = map[string]writeguard.FilesystemBinding{op.Resource.ID: *op.FilesystemBinding}
	}
	return request
}

// Only our own mount transition may differ when reading back an outcome.
func verifyFilesystemInstance(s inventory.Snapshot, op Operation) error {
	current, err := operationFilesystemBinding(s, op)
	if err != nil {
		return err
	}
	expected := *op.FilesystemBinding
	current.MountRecords = ""
	expected.MountRecords = ""
	if current != expected {
		return errors.New("FILESYSTEM_SOURCE_CHANGED")
	}
	return nil
}

func operationFilesystemBinding(s inventory.Snapshot, op Operation) (writeguard.FilesystemBinding, error) {
	if op.EditorMBR != nil && op.Kind == "unmount" {
		return writeguard.BindMBRFilesystem(s, op.Resource.ID)
	}
	if dataMountKind(op.Kind) {
		return writeguard.BindDataFilesystem(s, op.Resource.ID)
	}
	return writeguard.BindFilesystem(s, op.Resource.ID)
}
