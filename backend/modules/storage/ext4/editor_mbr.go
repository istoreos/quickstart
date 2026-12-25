package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (m *Service) editorMBRScope(ctx context.Context, s inventory.Snapshot, scope EditorScope) (EditorScope, []inventory.Resource, writeguard.Request, error) {
	req := writeguard.Request{Action: "ordinary-editor-ready"}
	disk, ok := s.Resource(scope.DiskID)
	if !ok || !scope.RebuildGPT || scope.RangeID != "" {
		return scope, nil, req, errors.New("MBR_REBUILD_SCOPE_INVALID")
	}
	probe, ok := m.provider.(mbrReader)
	if !ok {
		return scope, nil, req, errors.New("MBR_SOURCE_UNVERIFIED")
	}
	table, err := probe.MBR(ctx, disk)
	if err != nil {
		return scope, nil, req, err
	}
	if table.Sector == 0 || table.Total < 24*1024*1024/table.Sector {
		return scope, nil, req, errors.New("EDITOR_NO_GPT_CAPACITY: 预留首尾空间后不足16MiB")
	}
	resources, err := checkMBRRebuild(s, disk, table, true)
	if err != nil {
		return scope, nil, req, err
	}
	proof := &writeguard.MBRRebuild{DiskID: disk.ID, Digest: table.Digest, Partitions: map[string]writeguard.MBRFilesystem{}}
	type fact struct {
		ID       string
		Identity inventory.Identity
		FS, UUID string
	}
	facts := []fact{}
	for _, r := range resources {
		if r.Kind == "unallocated-range" {
			continue
		}
		facts = append(facts, fact{r.ID, r.Identity, r.Filesystem, r.Details["filesystemUUID"]})
		if r.Kind == "partition" {
			n, _ := integer(r.Details["partitionNumber"])
			proof.Partitions[r.ID] = writeguard.MBRFilesystem{Number: uint32(n), Type: r.Filesystem, UUID: r.Details["filesystemUUID"]}
		}
		for _, usage := range s.UsageFacts {
			if usage.Kind == "fstab" && usage.Device != "" && (usage.Device == r.CurrentPath || usage.DeviceKey != "" && usage.DeviceKey == r.Details["majorMinor"]) {
				return scope, nil, req, errors.New("EDITOR_DEVICE_MOUNT_REFERENCE: 请先从所属挂载设置核对唯一UUID引用")
			}
		}
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	baseline := digest([]any{disk.Identity, disk.Capacity.BlockBytes, table.Digest, table.Partitions, facts})
	if scope.Baseline != "" && scope.Baseline != baseline {
		return scope, nil, req, errors.New("EDITOR_SOURCE_CHANGED: 原MBR布局或文件系统已变化")
	}
	scope.Baseline = baseline
	req.MBRRebuild = proof
	req.Targets = []writeguard.Target{{ID: disk.ID, Mode: "unmount"}}
	return scope, resources, req, nil
}

func (m *Service) preflightMBRUnmount(ctx context.Context, scope EditorScope, allowed bool) (Preview, error) {
	var impacts []Impact
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		current, resources, req, err := m.editorMBRScope(ctx, s, scope)
		if err != nil {
			return req, err
		}
		if err = m.editorIdle(ctx, resources, true); err != nil {
			return req, err
		}
		disk, _ := s.Resource(scope.DiskID)
		_, sector, _ := geometry(disk)
		p := Parameters{MBRPreparation: &current}
		req.Action, req.Targets, req.Capabilities = "ordinary-ext4", nil, []string{"mount"}
		req.MountBindings = map[string]writeguard.FilesystemBinding{}
		for _, fs := range resources {
			if fs.Kind != "filesystem" || len(fs.Mounts) == 0 {
				continue
			}
			block, _ := s.Resource(fs.Parents[0])
			binding, e := writeguard.BindMBRFilesystem(s, block.ID)
			if e != nil {
				return req, e
			}
			if len(fs.Mounts) != 1 || binding.MountRecords == "" || mountPath(fs.Mounts[0]) != nil {
				return req, errors.New("MOUNT_SCOPE_UNSUPPORTED: 请先从所属模块核对挂载")
			}
			bounds, e := boundsFor(block, sector)
			if e != nil {
				return req, e
			}
			op := Operation{Kind: "unmount", Resource: editorResource(block), Parent: editorResource(disk), Sector: sector, Bounds: bounds, FSUUID: binding.UUID, MountPoint: fs.Mounts[0], FilesystemBinding: &binding, EditorMBR: req.MBRRebuild, OldUUIDs: []string{}}
			check, e := writeguard.Evaluate(s, ordinaryGuard(op), true)
			if e != nil {
				return req, e
			}
			op.ScopeFingerprint = check.Fingerprint
			p.Operations = append(p.Operations, op)
			req.Targets = append(req.Targets, writeguard.Target{ID: block.ID, Mode: "unmount"})
			req.MountBindings[block.ID] = binding
			impacts = append(impacts, Impact{Identity: disk.Identity, Model: disk.Model, ResourceID: block.ID, Name: block.Name, Path: block.CurrentPath, Effect: "卸载实际文件系统，保留文件、UUID及开机配置", Range: extent(bounds, sector), Metadata: []inventory.Extent{}, Preserved: []string{"文件", "UUID", "开机挂载配置"}})
		}
		if err = validateMBRUnmount(p); err != nil {
			return req, err
		}
		req.Parameters, err = json.Marshal(p)
		return req, err
	})
	if err != nil {
		return Preview{}, err
	}
	p, err := decodeParameters(plan)
	if err != nil {
		return Preview{}, err
	}
	steps, err := m.build(p)
	if err != nil {
		return Preview{}, err
	}
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.Name)
	}
	return Preview{plan, impacts, names, confirmation(p)}, nil
}
