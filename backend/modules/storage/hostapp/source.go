package hostapp

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func sourceRequest(r inventory.Resource) writeguard.Request {
	return writeguard.Request{Action: "lighthost-handoff", Targets: []writeguard.Target{{ID: r.ID, Mode: "erase"}}, Capabilities: []string{"lvm", "thin", "thin-check", "thin-size"}}
}
func CaptureSource(s inventory.Snapshot, r inventory.Resource) (PoolSource, error) {
	if r.Filesystem != "" || r.Details["pvUUID"] != "" {
		return PoolSource{}, errors.New("LIGHTHOST_LAYOUT_REQUIRED: 仅接收明确为空的来源；已有结构需通过用途规划")
	}
	if _, e := lvm.QualifiedSource(s, r); e != nil {
		return PoolSource{}, e
	}
	if r.Kind == "disk" && r.PartitionTable != "" {
		return PoolSource{}, errors.New("LIGHTHOST_LAYOUT_REQUIRED: 有分区表的来源请先通过用途布局明确保留与清空范围")
	}
	if r.Kind == "partition" {
		parent, _ := s.Resource(r.Parents[0])
		fresh := false
		for _, src := range s.Sources {
			if src.ID == "ranges:"+parent.ID && src.ReadState == inventory.Fresh {
				fresh = true
			}
		}
		if !fresh {
			return PoolSource{}, errors.New("LIGHTHOST_RANGE_UNKNOWN")
		}
	}
	check, e := writeguard.Evaluate(s, sourceRequest(r), true)
	if e != nil {
		return PoolSource{}, e
	}
	return PoolSource{Resource: r, Fingerprint: check.Fingerprint, UsageRevision: s.UsageRevision}, nil
}
func CheckSource(s inventory.Snapshot, p PoolSource) error {
	current, ok := s.Resource(p.Resource.ID)
	if !ok {
		return errors.New("LIGHTHOST_SOURCE_MISSING")
	}
	actual, e := CaptureSource(s, current)
	if e != nil {
		return e
	}
	if !sameGeometry(current, p.Resource) || p.Fingerprint == "" || actual.Fingerprint != p.Fingerprint || actual.UsageRevision != p.UsageRevision {
		return errors.New("LIGHTHOST_APPROVED_SOURCE_CHANGED: 当前资格、范围、容量或使用者与原确认不符，未继续清空")
	}
	return nil
}
