package lvm

import (
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Private to volumeOperation: no HTTP field or exported context grants access
// to a protected PV. Every command still invokes the admitted workflow check.
type volumeNamespaceKey struct{}
type volumeNamespace struct {
	pool   ownership.Pool
	volume *ownership.Volume
}

func (s *Session) poolInitializationAllowed() error {
	if s.volumeNamespace != nil {
		return errors.New("LVM_VOLUME_NAMESPACE_ONLY: 卷操作不能重新初始化PV、VG或thin池")
	}
	return nil
}
func (s *Session) volumeAllowed(p ownership.Pool, v ownership.Volume) error {
	if ns := s.volumeNamespace; ns != nil {
		if p != ns.pool || ns.volume == nil || v.ID != ns.volume.ID || v.UUID != ns.volume.UUID || v.Name != ns.volume.Name || v.PoolID != ns.pool.ID || v.FSUUID != ns.volume.FSUUID {
			return errors.New("LVM_VOLUME_NAMESPACE_CHANGED")
		}
	}
	return nil
}
func (s *Session) volumeResourceAllowed(r inventory.Resource) error {
	if ns := s.volumeNamespace; ns != nil {
		v := ns.volume
		if v == nil || v.UUID == "" || r.ID != "lv:"+v.UUID || r.Name != v.Name || r.Details["vgUUID"] != ns.pool.VGUUID || r.Details["pool_lv"] != ns.pool.PoolName || r.Details["rootSandboxClaim"] != "" {
			return errors.New("LVM_VOLUME_NAMESPACE_CHANGED")
		}
	}
	return nil
}
