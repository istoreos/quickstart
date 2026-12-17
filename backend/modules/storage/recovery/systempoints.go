package recovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

const SystemPointStatePath = ownership.RecoveryPath
const pendingPointReason = "原任务未完成登记，请核对原恢复点；不会重新创建"

type SystemPoint struct {
	Point        Point                 `json:"point"`
	Pool         ownership.Pool        `json:"pool"`
	Volume       ownership.Volume      `json:"volume"`
	SnapshotUUID string                `json:"snapshotUuid"`
	TaskKey      string                `json:"taskKey"`
	FreezeState  string                `json:"freezeState,omitempty"`
	FreezeMethod string                `json:"freezeMethod,omitempty"`
	FreezeBootID string                `json:"freezeBootId,omitempty"`
	FreezeMount  string                `json:"freezeMount,omitempty"`
	FreezeDevice string                `json:"freezeDevice,omitempty"`
	FreezeInode  uint64                `json:"freezeInode,string,omitempty"`
	Root         *RootPointInfo        `json:"root,omitempty"`
	Deletion     *RootPointDeletion    `json:"deletion,omitempty"`
	Runtime      *RootPointRuntime     `json:"runtime,omitempty"`
	Restoration  *RootPointRestoration `json:"restoration,omitempty"`
}
type systemPointState struct {
	Version int           `json:"version"`
	Records []SystemPoint `json:"records"`
}
type SystemPoints struct {
	Reader        Reader
	Ownership     ownership.Store
	Path          string
	HotplugReady  func(context.Context) error
	SnapshotReady func(context.Context) error
	root          *rootPointOwner
}

func snapshotTargetReady(ctx context.Context) error {
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probe, "dmsetup", "targets").Output()
	if err != nil {
		return errors.New("RECOVERY_SNAPSHOT_TARGET_UNKNOWN: 无法核实内核 snapshot target")
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "snapshot" {
			return nil
		}
	}
	return errors.New("RECOVERY_SNAPSHOT_TARGET_UNAVAILABLE: 当前内核未报告 snapshot target，无法创建卷恢复点")
}

func (n SystemPoints) snapshotReady(ctx context.Context) error {
	if n.SnapshotReady != nil {
		return n.SnapshotReady(ctx)
	}
	return snapshotTargetReady(ctx)
}

func (n SystemPoints) hotplugReady(ctx context.Context) error {
	if n.HotplugReady != nil {
		return n.HotplugReady(ctx)
	}
	return (hotplug.Native{}).Ready(ctx)
}

func (n SystemPoints) store() statefile.Store {
	path := n.Path
	if n.root != nil && path == "" {
		path = ownership.RootRecoveryPath
	}
	if path == "" {
		path = SystemPointStatePath
	}
	return statefile.Store{Path: path, Limit: 512 * 1024}
}
func (n SystemPoints) load() (systemPointState, []byte, error) {
	var st systemPointState
	raw, e := n.store().Load(&st)
	if e != nil {
		return st, nil, e
	}
	if raw == nil {
		st = systemPointState{Version: 1, Records: []SystemPoint{}}
	}
	if st.Version != 1 || st.Records == nil || len(st.Records) > 128 {
		return st, nil, errors.New("RECOVERY_SYSTEM_STATE_INVALID")
	}
	seen := map[string]bool{}
	for _, record := range st.Records {
		if seen[record.Point.ID] || !n.validRecord(record) {
			return st, nil, errors.New("RECOVERY_SYSTEM_POINT_INVALID")
		}
		seen[record.Point.ID] = true
	}
	return st, raw, nil
}
func (n SystemPoints) validRecord(record SystemPoint) bool {
	return viewID.MatchString(record.Point.ID) && record.Point.SourceID == record.Volume.ID && record.Point.Owner == "system" && n.validPointScope(record) && (record.Point.State == "preparing" || record.Point.State == "available" || record.Point.State == "unverified" || record.Point.State == "used" || record.Point.State == "deleted" || record.Point.State == "failed") && (ownership.Registry{Version: 1, Pools: []ownership.Pool{record.Pool}, Volumes: []ownership.Volume{record.Volume}}).Validate() == nil && validFreezeRecord(record)
}
func (n SystemPoints) save(record SystemPoint) error {
	if !n.validRecord(record) {
		return errors.New("RECOVERY_SYSTEM_POINT_INVALID")
	}
	st, raw, e := n.load()
	if e != nil {
		return e
	}
	found := false
	for i := range st.Records {
		if st.Records[i].Point.ID == record.Point.ID {
			previous := st.Records[i]
			if n.root != nil && previous.Runtime == nil && record.Runtime != nil && (previous.Point.State != "preparing" || previous.SnapshotUUID != "" || record.Point.State != "available" || record.SnapshotUUID == "") {
				return errors.New("ROOT_RECOVERY_RUNTIME_ADOPTION_REFUSED")
			}
			if n.root != nil && (previous.TaskKey != record.TaskKey || previous.Pool != record.Pool || previous.Volume != record.Volume || !reflect.DeepEqual(previous.Root, record.Root) || previous.Runtime != nil && !reflect.DeepEqual(previous.Runtime, record.Runtime) || previous.SnapshotUUID != "" && previous.SnapshotUUID != record.SnapshotUUID || previous.Restoration != nil && (record.Restoration == nil || previous.Restoration.TaskID != record.Restoration.TaskID)) {
				return errors.New("ROOT_RECOVERY_REGISTERED_IDENTITY_CHANGED")
			}
			if previous.Restoration != nil && record.Restoration != nil {
				if previous.Restoration.State == "done" && record.Restoration.State != "done" || previous.Restoration.State == "cleanup-pending" && record.Restoration.State == "boot-verified" {
					return errors.New("ROOT_RESTORE_POINT_PHASE_REWIND")
				}
			}
			st.Records[i] = record
			found = true
			break
		}
	}
	if !found {
		if len(st.Records) >= 128 {
			return errors.New("RECOVERY_SYSTEM_HISTORY_LIMIT")
		}
		st.Records = append(st.Records, record)
	}
	_, e = n.store().Save(st, raw)
	return e
}
func (n SystemPoints) owned(ctx context.Context, id string) (ownership.Pool, ownership.Volume, lvm.RecoveryFacts, error) {
	if n.root != nil {
		return n.rootOwned(ctx, id)
	}
	registry, _, e := n.Ownership.Load()
	if e != nil {
		return ownership.Pool{}, ownership.Volume{}, lvm.RecoveryFacts{}, e
	}
	return inspectSystemVolume(registry, n.Reader.Snapshot(ctx, true), id)
}
func inspectSystemVolume(registry ownership.Registry, snapshot inventory.Snapshot, id string) (ownership.Pool, ownership.Volume, lvm.RecoveryFacts, error) {
	for _, v := range registry.Volumes {
		if v.ID != id {
			continue
		}
		for _, p := range registry.Pools {
			if p.ID == v.PoolID {
				facts, e := lvm.InspectRecovery(snapshot, p, v)
				return p, v, facts, e
			}
		}
	}
	return ownership.Pool{}, ownership.Volume{}, lvm.RecoveryFacts{}, errors.New("RECOVERY_SYSTEM_OWNER_MISSING")
}
func (n SystemPoints) Sources(ctx context.Context, _ string) ([]Source, error) {
	if n.root != nil {
		return n.rootSources(ctx)
	}
	registry, _, e := n.Ownership.Load()
	if e != nil {
		return nil, e
	}
	out := []Source{}
	snapshot := n.Reader.Snapshot(ctx, true)
	history, _, historyError := n.load()
	freezeCapability := (freeze.Native{}).LVMAvailable(ctx)
	hotplugError := n.hotplugReady(ctx)
	snapshotError := n.snapshotReady(ctx)
	for _, v := range registry.Volumes {
		if v.State != "ready" {
			continue
		}
		s := Source{Owner: "system", ID: v.ID, ResourceID: "lv:" + v.UUID, Name: v.Name, Kind: "system_ext4", Generation: 1, Consistency: "offline", Coverage: []string{"所选系统应用卷内的全部 EXT4 数据"}, Exclusions: []string{"其他卷、外部 bind mount 和跨卷数据库一致性"}, BlockedActions: map[string]string{"clone": "RECOVERY_SYSTEM_CLONE_UNSUPPORTED: 系统卷克隆尚未开放"}}
		_, _, facts, e := inspectSystemVolume(registry, snapshot, v.ID)
		if e != nil {
			s.Reason = e.Error()
		} else {
			if e = lvm.OfflineRecovery(facts); e != nil {
				s.BlockedActions["create"] = e.Error()
				s.BlockedActions["restore"] = e.Error()
				if len(facts.Filesystem.Mounts) > 0 {
					s.Consistency = "filesystem"
					if freezeCapability != nil {
						s.BlockedActions["create"] = freezeCapability.Error()
					} else {
						file, openError := openFreezeMount(facts)
						if openError == nil {
							file.Close()
							delete(s.BlockedActions, "create")
						} else {
							s.BlockedActions["create"] = openError.Error()
						}
					}
				}
			}
			if e = lvm.CheckPoolWrite(facts.Pool); e != nil {
				s.BlockedActions["create"] = e.Error()
				s.BlockedActions["restore"] = e.Error()
			}
		}
		if historyError != nil {
			s.Reason = "RECOVERY_SYSTEM_HISTORY_UNKNOWN: 恢复点登记未核实，保留原记录"
		} else {
			for _, record := range history.Records {
				if record.Point.SourceID == v.ID && freezePending(record.FreezeState) {
					for _, action := range []string{"create", "restore", "delete", "backup"} {
						s.BlockedActions[action] = "RECOVERY_FREEZE_UNCONFIRMED: 冻结结果待所属模块核对"
					}
				}
			}
		}
		if hotplugError != nil {
			for _, action := range []string{"create", "restore", "delete", "backup"} {
				s.BlockedActions[action] = hotplugError.Error()
			}
		}
		if snapshotError != nil {
			s.BlockedActions["create"] = snapshotError.Error()
		}
		out = append(out, s)
	}
	return out, nil
}
func (n SystemPoints) record(ctx context.Context, source, id string) (SystemPoint, lvm.RecoveryFacts, error) {
	st, _, e := n.load()
	if e != nil {
		return SystemPoint{}, lvm.RecoveryFacts{}, e
	}
	for _, record := range st.Records {
		if record.Point.SourceID == source && record.Point.ID == id {
			p, v, facts, e := n.owned(ctx, source)
			if e != nil {
				return record, facts, e
			}
			if !reflect.DeepEqual(p, record.Pool) || !reflect.DeepEqual(v, record.Volume) {
				return record, facts, errors.New("RECOVERY_SYSTEM_REGISTRATION_CHANGED")
			}
			return record, facts, nil
		}
	}
	return SystemPoint{}, lvm.RecoveryFacts{}, errors.New("RECOVERY_SYSTEM_POINT_MISSING")
}
func (n SystemPoints) Points(ctx context.Context, _ string, source Source) ([]Point, error) {
	if source.Owner != "system" {
		return nil, errors.New("RECOVERY_SYSTEM_OWNER_REQUIRED")
	}
	st, _, e := n.load()
	if e != nil {
		return nil, e
	}
	if n.root != nil {
		return n.rootPointList(ctx, source, st.Records)
	}
	out := []Point{}
	registry, _, registryError := n.Ownership.Load()
	snapshot := n.Reader.Snapshot(ctx, true)
	for _, record := range st.Records {
		if record.Point.SourceID != source.ID {
			continue
		}
		point := record.Point
		if point.State == "preparing" {
			point.State = "unknown"
			point.Reason = pendingPointReason
		}
		if point.State == "unverified" {
			point.Reason = "冻结保护未完整确认，一致性未知；可以核对或删除此恢复点"
		}
		if point.State == "available" {
			currentPool, currentVolume, _, e := inspectSystemVolume(registry, snapshot, source.ID)
			if registryError != nil {
				e = registryError
			} else if e == nil && (!reflect.DeepEqual(currentPool, record.Pool) || !reflect.DeepEqual(currentVolume, record.Volume)) {
				e = errors.New("RECOVERY_SYSTEM_REGISTRATION_CHANGED")
			}
			if e == nil {
				var actual inventory.Resource
				actual, e = lvm.RecoverySnapshot(snapshot, record.Pool, record.Volume, point.ID, record.SnapshotUUID)
				if len(actual.Mounts) > 0 {
					point.Reason = "恢复点正在读取，请等待只读租约释放"
				}
			}
			if e != nil {
				point.State = "unknown"
				point.Reason = e.Error()
			}
		}
		out = append(out, point)
	}
	return out, nil
}
func (n SystemPoints) session(ctx context.Context, p ownership.Pool, v ownership.Volume) (*lvm.Session, error) {
	if !lease.Held(ctx) {
		return nil, errors.New("RECOVERY_SYSTEM_HOST_LEASE_REQUIRED")
	}
	pv, _, e := lvm.InspectRecoveryPool(n.Reader.Snapshot(ctx, true), p)
	if e != nil {
		return nil, e
	}
	check := func(ctx context.Context) error {
		registry, _, e := n.Ownership.Load()
		if e != nil {
			return e
		}
		poolFound, volumeFound := false, false
		for _, actual := range registry.Pools {
			if reflect.DeepEqual(actual, p) {
				poolFound = true
			}
		}
		for _, actual := range registry.Volumes {
			if reflect.DeepEqual(actual, v) {
				volumeFound = true
			}
		}
		if !poolFound || !volumeFound {
			return errors.New("RECOVERY_SYSTEM_OWNER_CHANGED")
		}
		snapshot := n.Reader.Snapshot(ctx, true)
		if _, _, e = lvm.InspectRecoveryPool(snapshot, p); e != nil {
			return e
		}
		origin, ok := snapshot.Resource("lv:" + v.UUID)
		if !ok || origin.Kind != "lv" || origin.Name != v.Name || origin.Identity.UUID != v.UUID || origin.Details["vgUUID"] != p.VGUUID || origin.ReadState != inventory.Fresh || origin.Capacity.BlockBytes == nil || *origin.Capacity.BlockBytes != v.ReservationBytes {
			return errors.New("RECOVERY_SYSTEM_ORIGIN_METADATA_CHANGED")
		}
		return nil
	}
	bound, e := (lvm.Native{Reader: n.Reader}).Open(ctx, pv, check)
	if e != nil {
		return nil, e
	}
	session, ok := bound.(*lvm.Session)
	if !ok {
		bound.Close()
		return nil, errors.New("RECOVERY_SYSTEM_NATIVE_SESSION_REQUIRED")
	}
	return session, nil
}
func (n SystemPoints) ExecutePoint(ctx context.Context, _ string, key string, source Source, d Draft, accepted func(string) error) (any, error) {
	if n.root != nil {
		return n.executeRootPoint(ctx, key, source, d, accepted)
	}
	if d.Action != "inspect" {
		if err := n.hotplugReady(ctx); err != nil {
			return nil, err
		}
	}
	if d.Action == "create" {
		if err := n.snapshotReady(ctx); err != nil {
			return nil, err
		}
	}
	p, v, before, e := n.owned(ctx, source.ID)
	if e != nil {
		return nil, e
	}
	session, e := n.session(ctx, p, v)
	if e != nil {
		return nil, e
	}
	defer session.Close()
	var record SystemPoint
	if d.Action == "create" {
		var nonce [16]byte
		if _, e = rand.Read(nonce[:]); e != nil {
			return nil, e
		}
		record = SystemPoint{Point: Point{ID: hex.EncodeToString(nonce[:]), Owner: "system", SourceID: v.ID, Name: d.Name, State: "preparing", Consistency: "offline", Scope: "offline_ext4", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}, Pool: p, Volume: v, TaskKey: key}
		if e = n.save(record); e != nil {
			return nil, e
		}
		if e = accepted(record.Point.ID); e != nil {
			return nil, e
		}
		var actual inventory.Resource
		if source.Consistency == "filesystem" {
			actual, e = n.createFrozen(ctx, session, &record)
		} else {
			actual, e = session.CreateRecoverySnapshot(ctx, p, v, record.Point.ID)
		}
		if e != nil {
			return map[string]any{"point": record.Point}, e
		}
		record.SnapshotUUID = actual.Identity.UUID
		record.Point.State = "available"
	} else {
		var facts lvm.RecoveryFacts
		record, facts, e = n.record(ctx, source.ID, d.PointID)
		if e != nil {
			return nil, e
		}
		if e = accepted(record.Point.ID); e != nil {
			return nil, e
		}
		switch d.Action {
		case "inspect":
			if freezePending(record.FreezeState) {
				if e = n.thawOrphan(ctx, &record); e != nil {
					return map[string]any{"point": record.Point}, e
				}
			}
			actual, e := lvm.RecoverySnapshot(n.Reader.Snapshot(ctx, true), p, v, record.Point.ID, record.SnapshotUUID)
			if e != nil {
				if errors.Is(e, lvm.ErrRecoverySnapshotMissing) {
					record.Point.State = "failed"
					if saveError := n.save(record); saveError != nil {
						return nil, saveError
					}
					break
				}
				return map[string]any{"point": record.Point}, e
			}
			record.SnapshotUUID = actual.Identity.UUID
			record.Point.State = "available"
			if record.Point.Consistency == "unknown" {
				record.Point.State = "unverified"
			}
		case "delete":
			if record.SnapshotUUID == "" {
				if _, e = lvm.RecoverySnapshot(n.Reader.Snapshot(ctx, true), p, v, record.Point.ID, ""); !errors.Is(e, lvm.ErrRecoverySnapshotMissing) {
					return nil, errors.New("RECOVERY_PENDING_POINT_NEEDS_INSPECTION")
				}
				record.Point.State = "deleted"
				break
			}
			if e = session.DeleteRecoverySnapshot(ctx, p, v, record.Point.ID, record.SnapshotUUID); e != nil {
				return map[string]any{"point": record.Point}, e
			}
			record.Point.State = "deleted"
		case "restore":
			if e = lvm.OfflineRecovery(facts); e != nil {
				return nil, e
			}
			if e = session.RestoreRecoverySnapshot(ctx, p, v, record.Point.ID, record.SnapshotUUID); e != nil {
				return map[string]any{"point": record.Point}, e
			}
			record.Point.State = "used"
		default:
			return nil, errors.New("RECOVERY_SYSTEM_ACTION_UNSUPPORTED")
		}
	}
	response := map[string]any{"poolBefore": samplePool(before.Pool)}
	_, _, after, readError := n.owned(ctx, source.ID)
	if readError == nil {
		response["poolAfter"] = samplePool(after.Pool)
	} else {
		response["poolSamplingState"] = "unknown"
	}
	if d.Action == "delete" {
		record.Point.Space = &PointSpace{Before: samplePool(before.Pool), State: "unknown"}
		if readError == nil {
			record.Point.Space.After = samplePool(after.Pool)
			if before.Pool.Details["thinStatusState"] == "fresh" && after.Pool.Details["thinStatusState"] == "fresh" {
				record.Point.Space.State = "fresh"
			}
		}
	}
	if e = n.save(record); e != nil {
		return map[string]any{"point": record.Point}, e
	}
	points, e := n.Points(ctx, "", source)
	response["points"] = points
	response["point"] = record.Point
	return response, e
}
func samplePool(pool inventory.Resource) map[string]string {
	return map[string]string{"sampledAt": pool.Capacity.SampledAt, "state": pool.Details["thinStatusState"], "dataUsedBlocks": pool.Details["thinDataUsedBlocks"], "dataTotalBlocks": pool.Details["thinDataTotalBlocks"], "metadataUsedBlocks": pool.Details["thinMetadataUsedBlocks"], "metadataTotalBlocks": pool.Details["thinMetadataTotalBlocks"]}
}

type PointOwners struct {
	LightHost PointProvider
	System    PointProvider
}

func (n PointOwners) Sources(ctx context.Context, session string) ([]Source, error) {
	a, e := n.LightHost.Sources(ctx, session)
	b, f := n.System.Sources(ctx, session)
	return append(a, b...), errors.Join(e, f)
}
func (n PointOwners) owner(owner string) (PointProvider, error) {
	switch owner {
	case "lighthost":
		return n.LightHost, nil
	case "system":
		return n.System, nil
	}
	return nil, errors.New("RECOVERY_OWNER_UNKNOWN")
}
func (n PointOwners) Points(ctx context.Context, session string, source Source) ([]Point, error) {
	p, e := n.owner(source.Owner)
	if e != nil {
		return nil, e
	}
	return p.Points(ctx, session, source)
}
func (n PointOwners) ExecutePoint(ctx context.Context, session, key string, source Source, d Draft, accepted func(string) error) (any, error) {
	p, e := n.owner(source.Owner)
	if e != nil {
		return nil, e
	}
	return p.ExecutePoint(ctx, session, key, source, d, accepted)
}
