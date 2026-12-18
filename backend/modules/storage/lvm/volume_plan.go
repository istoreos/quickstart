package lvm

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Compact static facts bound into the confirmation; live pressure and sampling
// do not invalidate a plan, but are checked again immediately before allocation.
type LVFact struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Bytes    string   `json:"bytes"`
	Parents  []string `json:"parents"`
	Role     string   `json:"role"`
	Tags     string   `json:"tags"`
	Pool     string   `json:"pool"`
	Origin   string   `json:"origin"`
	Chunk    string   `json:"chunk"`
	Metadata string   `json:"metadata"`
}

func layout(s inventory.Snapshot, vg string) []LVFact {
	facts := []LVFact{}
	for _, r := range s.Resources {
		if (r.Kind != "lv" && r.Kind != "thin-pool") || r.Details["vgUUID"] != vg {
			continue
		}
		size := ""
		if r.Capacity.BlockBytes != nil {
			size = *r.Capacity.BlockBytes
		}
		facts = append(facts, LVFact{ID: r.ID, Kind: r.Kind, Name: r.Name, Bytes: size, Parents: r.Parents, Role: r.Details["lv_role"], Tags: r.Details["lv_tags"], Pool: r.Details["pool_lv"], Origin: r.Details["origin"], Chunk: r.Details["chunk_size"], Metadata: r.Details["lv_metadata_size"]})
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	return facts
}
func registryDigest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func volumeFS(s inventory.Snapshot, lv inventory.Resource) (inventory.Resource, bool) {
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
			return r, true
		}
	}
	return inventory.Resource{}, false
}
func newVolume(p ownership.Pool, purpose string, size uint64) (ownership.Volume, error) {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ownership.Volume{}, err
	}
	id := hex.EncodeToString(nonce[:])
	uuid, err := newFilesystemUUID()
	if err != nil {
		return ownership.Volume{}, err
	}
	return ownership.Volume{ID: id, PoolID: p.ID, Name: "vol_" + id, Purpose: purpose, FSUUID: uuid, ReservationBytes: fmt.Sprint(size), State: "preparing"}, nil
}
func newFilesystemUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 15) | 0x40
	raw[8] = (raw[8] & 63) | 0x80
	uuid := hex.EncodeToString(raw[:])
	return uuid[:8] + "-" + uuid[8:12] + "-" + uuid[12:16] + "-" + uuid[16:20] + "-" + uuid[20:], nil
}

func poolFacts(s inventory.Snapshot, p ownership.Pool) (inventory.Resource, inventory.Resource, inventory.Resource, error) {
	if !fresh(s, "lvm") || !fresh(s, "system-ownership") || p.State != "ready" {
		return inventory.Resource{}, inventory.Resource{}, inventory.Resource{}, errors.New("LVM_OWNERSHIP_NOT_READY")
	}
	vg, ok := s.Resource("vg:" + p.VGUUID)
	if !ok || vg.Owner != "system" || vg.Details["systemOwnershipState"] != "verified" || vg.Name != p.VGName || !hasTag(vg.Details["vgTags"], p.Tag) || len(vg.Parents) != 1 || vg.Details["pvCount"] != "1" {
		return inventory.Resource{}, vg, inventory.Resource{}, errors.New("LVM_VG_PROOF_CHANGED")
	}
	source, ok := s.Resource(vg.Parents[0])
	if !ok || source.Owner != "system" || source.Details["pvUUID"] != p.PVUUID || source.Details["vgUUID"] != p.VGUUID {
		return source, vg, inventory.Resource{}, errors.New("LVM_PV_PROOF_CHANGED")
	}
	proof, err := QualifiedSource(s, source)
	if err != nil || !ownership.MatchesRegisteredSource(p.Source, proof) {
		return source, vg, inventory.Resource{}, errors.New("LVM_SOURCE_PROOF_CHANGED")
	}
	pool, ok := s.Resource("lv:" + p.PoolUUID)
	if !ok || pool.Owner != "system" || pool.ReadState != inventory.Fresh || pool.Kind != "thin-pool" || pool.Name != p.PoolName || pool.Details["systemOwnershipState"] != "verified" || !hasTag(pool.Details["lv_tags"], p.Tag) || pool.Details["vgUUID"] != p.VGUUID {
		return source, vg, pool, errors.New("LVM_POOL_PROOF_CHANGED")
	}
	return source, vg, pool, nil
}

func validateContents(s inventory.Snapshot, registry ownership.Registry, p ownership.Pool, actor string) error {
	for _, source := range s.Sources {
		if source.ID == "root-recovery" && source.ReadState != inventory.Fresh {
			return errors.New("LVM_ROOT_POINTS_UNKNOWN: 根恢复点登记尚未核实")
		}
	}
	known := map[string]ownership.Volume{}
	count := 0
	for _, v := range registry.Volumes {
		if v.PoolID != p.ID {
			continue
		}
		count++
		if v.ID != actor && v.State != "ready" {
			return errors.New("LVM_VOLUME_PARTIAL: 池内有未完成卷任务，请先处理实际状态")
		}
		if v.UUID != "" {
			known["lv:"+v.UUID] = v
		}
	}
	if count > maxPoolVolumes {
		return errors.New("LVM_VOLUME_LIMIT: 单池最多32个应用卷；任务与资源记录保持有界")
	}
	for _, r := range s.Resources {
		if (r.Kind != "lv" && r.Kind != "thin-pool") || r.Details["vgUUID"] != p.VGUUID {
			continue
		}
		if r.ID == "lv:"+p.PoolUUID {
			continue
		}
		role := r.Details["lv_role"]
		if role == "private,thin,pool,data" || role == "private,thin,pool,metadata" || role == "private,pool,spare" {
			continue
		}
		if id := r.Details["rootRecoveryPoint"]; id != "" && fresh(s, "root-recovery") && r.Protected {
			origin, ok := known["lv:"+r.Details["rootRecoveryOrigin"]]
			if !ok {
				for _, v := range registry.Volumes {
					if v.PoolID == p.ID && v.UUID == r.Details["rootRecoveryOrigin"] {
						origin, ok = v, true
					}
				}
			}
			if ok && origin.Purpose == "generic" && origin.Initialization == "raw" {
				if _, err := RecoverySnapshot(s, p, origin, id, r.Identity.UUID); err == nil {
					continue
				}
			}
		}
		v, ok := known[r.ID]
		if !ok || r.Kind != "lv" || r.Name != v.Name || r.Details["segtype"] != "thin" || r.Details["pool_lv"] != p.PoolName || r.Details["origin"] != "" || !hasTag(r.Details["lv_tags"], p.Tag) || r.Owner != "system" {
			return errors.New("LVM_FOREIGN_OR_SNAPSHOT: 池内有未登记卷、恢复点或未知结构，暂停通用变更")
		}
		actual, e1 := blockBytes(r)
		reserved, e2 := number(v.ReservationBytes)
		if e1 != nil || e2 != nil || actual > reserved || v.State != "growing" && actual != reserved {
			return errors.New("LVM_VOLUME_SIZE_DRIFT: 实际LV容量与登记预留不一致，暂停分配并核对原任务")
		}
		delete(known, r.ID)
	}
	if len(known) > 0 {
		return errors.New("LVM_REGISTERED_VOLUME_MISSING")
	}
	return nil
}
func checkReservation(s inventory.Snapshot, registry ownership.Registry, p ownership.Pool, replace string, size uint64) error {
	_, vg, pool, err := poolFacts(s, p)
	if err != nil {
		return err
	}
	if err = checkPoolPressure(pool); err != nil {
		return err
	}
	metadata, e1 := number(pool.Details["lv_metadata_size"])
	extent, e2 := number(vg.Details["vgExtentBytes"])
	if e1 != nil || e2 != nil || extent != extentBytes || metadata > 1<<30 || vg.Capacity.VGFreeBytes == nil {
		return errors.New("LVM_RESERVE_UNKNOWN")
	}
	free, err := number(*vg.Capacity.VGFreeBytes)
	if err != nil || free < 2*metadata+4*extent {
		return errors.New("LVM_VG_RESERVE_LOW: VG维护余量不足，暂停新增或扩容")
	}
	capacity, err := blockBytes(pool)
	if err != nil {
		return err
	}
	total := size
	for _, v := range registry.Volumes {
		if v.PoolID != p.ID || v.ID == replace {
			continue
		}
		reservation, e := number(v.ReservationBytes)
		if e != nil || reservation > capacity || total > capacity-reservation {
			return errors.New("LVM_NO_OVERCOMMIT: 卷逻辑上限合计不能超过真实thin数据容量")
		}
		total += reservation
	}
	if total > capacity {
		return errors.New("LVM_NO_OVERCOMMIT: 卷逻辑上限合计不能超过真实thin数据容量")
	}
	return nil
}

func (m *Service) compileVolume(ctx context.Context, s inventory.Snapshot, draft Draft, strict bool) (writeguard.Request, []string, error) {
	var req writeguard.Request
	switch draft.Kind {
	case "create-system-volume", "grow-system-volume", "delete-system-volume", "grow-system-filesystem", "finish-system-volume", "initialize-system-volume", "mount-system-volume", "unmount-system-volume", "release-system-volume-mount", "reformat-system-volume", "finish-reformat-system-volume":
	default:
		return req, nil, errors.New("LVM_OPERATION_UNSUPPORTED")
	}
	if draft.Kind != "create-system-volume" && (draft.Name != "" || draft.Purpose != "") {
		return req, nil, errors.New("LVM_OPERATION_FIELDS_INVALID")
	}
	if draft.Kind != "create-system-volume" && draft.Kind != "initialize-system-volume" && draft.Initialization != "" {
		return req, nil, errors.New("LVM_OPERATION_FIELDS_INVALID")
	}
	if draft.Kind != "create-system-volume" && draft.Kind != "initialize-system-volume" && draft.Kind != "mount-system-volume" && (draft.MountPoint != "" || draft.AutoMount != nil) {
		return req, nil, errors.New("LVM_OPERATION_FIELDS_INVALID")
	}
	target, ok := s.Resource(draft.ResourceID)
	if !ok {
		return req, nil, errors.New("RESOURCE_MISSING")
	}
	registry, raw, err := m.store.Load()
	if err != nil {
		return req, nil, err
	}
	var p ownership.Pool
	var v ownership.Volume
	reconcilesUUID := false
	if draft.Kind == "create-system-volume" {
		for _, candidate := range registry.Pools {
			if target.Kind == "thin-pool" && candidate.PoolUUID == target.Identity.UUID {
				p = candidate
				break
			}
		}
	} else {
		for _, candidate := range registry.Volumes {
			if target.Kind == "lv" && candidate.UUID == target.Identity.UUID {
				v = candidate
				break
			}
			if draft.Kind == "finish-system-volume" && candidate.UUID == "" && candidate.Purpose == "generic" && candidate.Name == target.Name {
				v, err = pendingVolume(s, registry, candidate, target)
				if err != nil {
					return req, nil, err
				}
				reconcilesUUID = true
				break
			}
		}
		for _, candidate := range registry.Pools {
			if candidate.ID == v.PoolID {
				p = candidate
				break
			}
		}
	}
	if p.ID == "" {
		return req, nil, errors.New("LVM_REGISTERED_OWNER_REQUIRED: 只有本模块登记并核实的系统卷可以修改")
	}
	source, _, pool, err := poolFacts(s, p)
	if err != nil {
		return req, nil, err
	}
	contentRegistry := registry
	if reconcilesUUID {
		contentRegistry = registryWithVolume(registry, v)
	}
	if err = validateContents(s, contentRegistry, p, v.ID); err != nil {
		return req, nil, err
	}
	op := Operation{Kind: draft.Kind, Source: source, Target: target, Pool: p, Volume: v, RegistryDigest: registryDigest(raw), PoolLayout: layout(s, p.VGUUID)}
	op.ReconcilesUUID = reconcilesUUID
	if draft.Kind == "create-system-volume" {
		if draft.Purpose == "" {
			draft.Purpose = "generic"
		}
		if draft.Purpose != "docker" && draft.Purpose != "lighthost-management" && draft.Purpose != "generic" {
			return req, nil, errors.New("LVM_PURPOSE_UNSUPPORTED")
		}
		size, e := number(draft.Bytes)
		if e != nil {
			return req, nil, e
		}
		if e = volumeSize(size); e != nil {
			return req, nil, e
		}
		count := 0
		for _, record := range registry.Volumes {
			if record.PoolID == p.ID {
				count++
			}
		}
		if count >= maxPoolVolumes {
			return req, nil, errors.New("LVM_VOLUME_LIMIT")
		}
		if e = checkReservation(s, registry, p, "", size); e != nil {
			return req, nil, e
		}
		if strict && !(draft.Purpose == "generic" && draft.Initialization == "raw") {
			if e = m.provider.ValidateFormat(ctx, size); e != nil {
				return req, nil, e
			}
		}
		op.Volume, e = newVolume(p, draft.Purpose, size)
		if e != nil {
			return req, nil, e
		}
		op.TargetBytes = size
		if draft.Purpose == "generic" {
			op.Volume.InitialAlias = strings.TrimSpace(draft.Name)
			if !ownership.ValidInitialAlias(op.Volume.InitialAlias) {
				return req, nil, errors.New("LVM_VOLUME_NAME_INVALID: 显示名称最多48个字符，不能含控制字符")
			}
			if op.Volume.InitialAlias == "" {
				op.Volume.InitialAlias = "存储卷"
			}
			if m.initialAlias == nil {
				return req, nil, errors.New("LVM_NAME_NOT_CONNECTED")
			}
			if e = setInitialization(&op.Volume, draft); e != nil {
				return req, nil, e
			}
		} else if draft.Name != "" || draft.Initialization != "" || draft.MountPoint != "" || draft.AutoMount != nil {
			return req, nil, errors.New("LVM_LEGACY_VOLUME_FIELDS_INVALID")
		}
	} else {
		fs, hasFS := volumeFS(s, target)
		op.Filesystem = fs
		if draft.Kind == "initialize-system-volume" || draft.Kind == "mount-system-volume" || draft.Kind == "unmount-system-volume" || draft.Kind == "release-system-volume-mount" || draft.Kind == "reformat-system-volume" || draft.Kind == "finish-reformat-system-volume" {
			if v.Purpose != "generic" {
				return req, nil, errors.New("LVM_GENERIC_VOLUME_REQUIRED: 历史应用卷与Incus卷由所属模块管理")
			}
		}
		if draft.Kind == "initialize-system-volume" {
			if v.State != "ready" || v.Initialization != "raw" || hasFS || target.Filesystem != "" {
				return req, nil, errors.New("LVM_BLANK_REGISTERED_VOLUME_REQUIRED")
			}
			if err = setInitialization(&op.Volume, draft); err != nil {
				return req, nil, err
			}
			if op.Volume.Initialization == "raw" {
				return req, nil, errors.New("LVM_INITIALIZATION_REQUIRED")
			}
			op.Volume.State = "preparing"
		}
		if draft.Kind == "finish-system-volume" || draft.Kind == "initialize-system-volume" {
			if op.Volume.State != "preparing" || v.UUID == "" {
				return req, nil, errors.New("LVM_INITIALIZATION_INTENT_REQUIRED")
			}
			size, e := number(v.ReservationBytes)
			if e != nil {
				return req, nil, e
			}
			actual, e := blockBytes(target)
			if e != nil || actual != size {
				return req, nil, errors.New("LVM_PARTIAL_VOLUME_SIZE_CHANGED")
			}
			if hasFS && (fs.Filesystem != "ext4" || fs.Identity.UUID != v.FSUUID || !fs.Identity.Reliable) || !hasFS && target.Filesystem != "" {
				return req, nil, errors.New("LVM_PARTIAL_VOLUME_SIGNATURE_CHANGED")
			}
			if e = checkReservation(s, registry, p, v.ID, size); e != nil {
				return req, nil, e
			}
			if strict && !hasFS && op.Volume.Initialization != "raw" {
				if e = m.provider.ValidateFormat(ctx, size); e != nil {
					return req, nil, e
				}
			}
			op.TargetBytes = size
		} else {
			rawDelete := draft.Kind == "delete-system-volume" && v.Purpose == "generic" && v.Initialization == "raw" && !hasFS && target.Filesystem == ""
			expectedFS := v.FSUUID
			if draft.Kind == "finish-reformat-system-volume" {
				expectedFS = v.PendingFSUUID
			}
			if !rawDelete && (!hasFS || fs.Filesystem != "ext4" || !fs.Identity.Reliable || fs.Identity.UUID != expectedFS) {
				return req, nil, errors.New("LVM_FILESYSTEM_PROOF_REQUIRED: 卷的EXT4类型与UUID尚未核实")
			}
			if (draft.Kind == "grow-system-volume" || draft.Kind == "grow-system-filesystem") && (fs.Details["ext4GeometryState"] != "fresh" || len(fs.Mounts) == 0 && fs.Details["ext4OfflineResizeReady"] != "true") {
				return req, nil, errors.New("EXT4_CHECK_REQUIRED: 此未挂载文件系统需要先完成离线检查，或挂载后在线扩容；不会强制跳过安全检查")
			}
			if draft.Kind == "grow-system-volume" || draft.Kind == "grow-system-filesystem" {
				state, e := number(fs.Details["ext4SuperblockState"])
				if e != nil || state&2 != 0 {
					return req, nil, errors.New("EXT4_NEEDS_CHECK: 文件系统错误状态未知或已记录错误，需先核实维护")
				}
			}
		}
		actual, e := blockBytes(target)
		if e != nil {
			return req, nil, e
		}
		op.TargetBytes = actual
		switch draft.Kind {
		case "reformat-system-volume":
			if v.State != "ready" || v.Initialization == "raw" || len(fs.Mounts) != 0 || len(target.Mounts) != 0 {
				return req, nil, errors.New("LVM_OFFLINE_VOLUME_REQUIRED: 请先卸载卷")
			}
			if target.Details["configuredMount"] != "" || fs.Details["configuredMount"] != "" {
				return req, nil, errors.New("LVM_PERSISTENT_MOUNT: 请先解除该卷的开机挂载配置")
			}
			if !fresh(s, "applications") || !fresh(s, "mounts") {
				return req, nil, errors.New("LVM_USAGE_UNKNOWN")
			}
			if strict {
				if err = m.provider.ValidateFormat(ctx, actual); err != nil {
					return req, nil, err
				}
			}
			op.Volume.PendingFSUUID, err = newFilesystemUUID()
			if err != nil {
				return req, nil, err
			}
			op.Volume.State = "reformatting"
			op.Volume.Initialization, op.Volume.MountPoint, op.Volume.AutoMount = "format", "", false
		case "finish-reformat-system-volume":
			if v.State != "reformatting" || v.PendingFSUUID == "" || len(fs.Mounts) != 0 || len(target.Mounts) != 0 || fs.Details["configuredMount"] != "" || target.Details["configuredMount"] != "" {
				return req, nil, errors.New("LVM_REFORMAT_RESULT_NOT_READY")
			}
		case "mount-system-volume":
			if v.State != "ready" {
				return req, nil, errors.New("LVM_VOLUME_PARTIAL")
			}
			if err = setInitialization(&op.Volume, Draft{Initialization: "mount", MountPoint: draft.MountPoint, AutoMount: draft.AutoMount}); err != nil {
				return req, nil, err
			}
			if len(fs.Mounts) > 0 && (len(fs.Mounts) != 1 || fs.Mounts[0] != op.Volume.MountPoint) {
				return req, nil, errors.New("LVM_ALREADY_MOUNTED: 请先卸载原目录")
			}
			op.Volume.State = "preparing"
		case "unmount-system-volume":
			if v.State != "ready" || len(fs.Mounts) != 1 {
				return req, nil, errors.New("LVM_SINGLE_MOUNT_REQUIRED")
			}
			op.Volume.MountPoint = fs.Mounts[0]
		case "release-system-volume-mount":
			if !fresh(s, "applications") {
				return req, nil, errors.New("LVM_MOUNT_POLICY_UNVERIFIED: 开机挂载引用尚未完整读取")
			}
			if v.State != "ready" || len(fs.Mounts) != 0 || len(target.Mounts) != 0 {
				return req, nil, errors.New("LVM_OFFLINE_VOLUME_REQUIRED: 请先卸载卷并释放使用方")
			}
			if v.MountPoint == "" || fs.Details["configuredMount"] != v.MountPoint || target.Details["configuredMount"] != "" && target.Details["configuredMount"] != v.MountPoint || fs.Details["fstabState"] == "ambiguous" || fs.Details["fstabSection"] == "" || strings.HasPrefix(fs.Details["fstabSection"], "@") || fs.Details["automaticMount"] != "true" && fs.Details["automaticMount"] != "false" {
				return req, nil, errors.New("LVM_MOUNT_POLICY_UNVERIFIED: 开机挂载配置与登记卷不一致")
			}
		case "grow-system-volume":
			if v.State != "ready" && !(v.State == "growing" && v.ReservationBytes == draft.Bytes) {
				return req, nil, errors.New("LVM_VOLUME_PARTIAL")
			}
			size, e := number(draft.Bytes)
			if e != nil {
				return req, nil, e
			}
			if e = volumeSize(size); e != nil {
				return req, nil, e
			}
			if size <= actual {
				return req, nil, errors.New("LVM_GROW_ONLY: 目标容量必须大于现有LV，不能缩容或重放扩容")
			}
			if e = checkReservation(s, registry, p, v.ID, size); e != nil {
				return req, nil, e
			}
			op.TargetBytes = size
		case "grow-system-filesystem":
			if v.State != "growing" || fs.Details["ext4GeometryState"] != "fresh" || fs.Capacity.FilesystemBytes == nil {
				return req, nil, errors.New("LVM_FILESYSTEM_RECONCILIATION_REQUIRED")
			}
			reserved, e := number(v.ReservationBytes)
			if e != nil || actual != reserved {
				return req, nil, errors.New("LVM_BLOCK_GROW_NOT_COMPLETE: LV尚未达到已确认容量，不能只执行文件系统扩展")
			}
			op.TargetBytes = actual
		case "delete-system-volume":
			if target.Details["origin"] != "" {
				return req, nil, errors.New("LVM_SNAPSHOT_PRESENT")
			}
			if target.Details["configuredMount"] != "" || fs.Details["configuredMount"] != "" {
				return req, nil, errors.New("LVM_PERSISTENT_MOUNT: 请先明确解除该卷的持久挂载配置，再删除未使用卷")
			}
		}
		if draft.Kind == "delete-system-volume" || draft.Kind == "reformat-system-volume" || draft.Kind == "finish-reformat-system-volume" {
			for _, child := range s.Resources {
				if child.Details["origin"] == v.UUID || child.Details["rootRecoveryOrigin"] == v.UUID {
					return req, nil, errors.New("LVM_SNAPSHOT_PRESENT: 请先删除此卷的恢复点")
				}
			}
		}
	}
	if mountsVolume(op) {
		if err = m.checkVolumeMount(ctx, s, op, strict); err != nil {
			return req, nil, err
		}
	}
	if draft.Kind != "delete-system-volume" && draft.Kind != "create-system-volume" && draft.Kind != "unmount-system-volume" && draft.Kind != "release-system-volume-mount" && draft.Kind != "reformat-system-volume" && draft.Kind != "finish-reformat-system-volume" {
		if err = checkPoolPressure(pool); err != nil {
			return req, nil, err
		}
	}
	if draft.Kind == "delete-system-volume" || draft.Kind == "reformat-system-volume" {
		if err = checkPoolDeletion(pool); err != nil {
			return req, nil, err
		}
	}
	if op.Volume.Purpose == "generic" {
		op.Label = op.Volume.InitialAlias
		if op.Label == "" && m.volumeLabel != nil {
			op.Label = m.volumeLabel(op.Target.ID, op.Target.Identity.Key)
		}
		if op.Label == "" {
			op.Label = op.Volume.Name
		}
	}
	req = poolGuard(op)
	check, err := writeguard.Evaluate(s, req, true)
	if err != nil {
		return req, nil, err
	}
	op.ScopeFingerprint = check.Fingerprint
	req.Parameters, err = json.Marshal(Parameters{Operations: []Operation{op}})
	if draft.Kind == "reformat-system-volume" {
		return req, []string{fmt.Sprintf("目标卷 %s；LV UUID %s；容量 %d 字节", op.Label, v.UUID, op.TargetBytes), "原 EXT4 UUID " + v.FSUUID + " 将废弃；新 UUID " + op.Volume.PendingFSUUID, "永久清空此卷全部文件，保留 LV、容量及同池其他卷；中断后只核实结果，不自动再次格式化"}, err
	}
	if draft.Kind == "finish-reformat-system-volume" {
		return req, []string{"只读核实上次格式化得到的新 EXT4 UUID " + v.PendingFSUUID, "仅更新卷登记；不再次执行 mkfs"}, err
	}
	if draft.Kind == "delete-system-volume" {
		return req, []string{fmt.Sprintf("目标卷 %s；LV UUID %s；容量 %d 字节", op.Label, v.UUID, op.TargetBytes), "永久删除此卷及全部文件，保留同池其他卷；不会自动回滚"}, err
	}
	return req, []string{fmt.Sprintf("系统专属池 %s；PV %s、VG %s、池 %s", p.ID, p.PVUUID, p.VGUUID, p.PoolUUID), "新卷创建后为未接入；不会自动切换Docker/LightHost目录", fmt.Sprintf("目标卷逻辑上限 %d 字节；LV块容量与EXT4容量分别核实", op.TargetBytes), "无自动回滚；块扩容成功但EXT4失败时保留实际状态，后续只处理文件系统"}, err
}
func volumeSteps(kind string) []string {
	switch kind {
	case "reformat-system-volume":
		return []string{"核对卷已卸载、无使用方、开机配置和恢复点", "保存一次性重新格式化意图", "清空原 EXT4 并创建新 UUID", "读回文件系统后保存新身份；中断时不重复格式化"}
	case "finish-reformat-system-volume":
		return []string{"只读核实上次格式化产生的 EXT4 与 UUID", "登记已核实结果；不再次格式化"}
	case "finish-system-volume":
		return []string{"核对原创建登记与已建LV", "仅完成尚未格式化的EXT4步骤", "保留已有匹配文件系统并保存为未接入卷"}
	case "create-system-volume":
		return []string{"核对归属与池余量", "持久保存卷意图", "创建并登记真实LV UUID", "格式化新卷并核实EXT4", "保存为未接入卷"}
	case "grow-system-volume":
		return []string{"核对卷与容量预留", "持久保存扩容意图", "扩大并核实LV块容量", "扩展并核实EXT4容量"}
	case "grow-system-filesystem":
		return []string{"核对已扩大LV与原文件系统UUID", "仅扩展并核实EXT4容量"}
	case "release-system-volume-mount":
		return []string{"核对原卷、EXT4 UUID、唯一开机挂载配置和当前无挂载/使用方", "只移除该卷的开机挂载配置，保留卷、文件和恢复点", "读回确认配置消失；删除卷需重新核对资格"}
	default:
		return []string{"重新核对无挂载/消费者/恢复点", "按UUID删除卷", "核实实际删除并清理卷登记"}
	}
}
