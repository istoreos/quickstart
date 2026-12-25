package purpose

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (m *Service) PlanEditorUse(ctx context.Context, s inventory.Snapshot, role string, bytes uint64) (ext4.EditorOwnerSpec, error) {
	spec := ext4.EditorOwnerSpec{Purpose: role, Capabilities: []string{"lvm", "thin", "thin-check", "thin-size"}}
	if role != "apps" && role != "host" || bytes < 256*alignment {
		return spec, errors.New("EDITOR_OWNER_CAPACITY: 应用或主机存储至少256 MiB")
	}
	for _, cap := range spec.Capabilities {
		if !s.Has(cap) {
			return spec, errors.New("EDITOR_OWNER_CAPABILITY: 尚未就绪：" + cap)
		}
	}
	id, err := newID()
	if err != nil {
		return spec, err
	}
	part := Part{Purpose: role, Bytes: bytes, Pool: ownership.Pool{ID: id, Tag: "quickstart." + id, VGName: "qs_" + id, PoolName: "apps", State: "preparing"}}
	if role == "host" {
		for _, cap := range s.Capabilities {
			if cap.Feature == "lighthost" && cap.ReasonCode == "OWNER_NOT_INSTALLED" {
				return spec, errors.New("OWNER_NOT_INSTALLED: 未安装 LightHost")
			}
		}
		if m.hosts == nil {
			return spec, errors.New("HOST_RECEIVER_NOT_READY")
		}
		if err = m.hosts.Ready(ctx); err != nil {
			return spec, err
		}
		sum := sha256.Sum256([]byte(id))
		part.Pool.VGName = "qs_host_" + hex.EncodeToString(sum[:8])
		part.Pool.PoolName = part.Pool.VGName
	} else {
		if m.apps == nil {
			return spec, errors.New("APPLICATION_STORAGE_NOT_READY")
		}
		capacity, e := m.apps.PlanCapacity(ctx, bytes)
		if e != nil {
			return spec, e
		}
		part.PoolCapacity = &capacity
	}
	spec.Payload, err = json.Marshal(part)
	return spec, err
}

func (m *Service) PrepareEditorUse(ctx context.Context, s inventory.Snapshot, block inventory.Resource, spec ext4.EditorOwnerSpec, session string) error {
	var part Part
	if json.Unmarshal(spec.Payload, &part) != nil || part.Purpose != spec.Purpose {
		return errors.New("EDITOR_OWNER_PLAN_INVALID")
	}
	if block.Kind != "partition" || block.Filesystem != "" || block.ReadState != inventory.Fresh || !block.Identity.Reliable {
		return errors.New("EDITOR_OWNER_NODE_UNVERIFIED")
	}
	if part.Purpose == "host" {
		if m.hosts == nil {
			return errors.New("HOST_RECEIVER_NOT_READY")
		}
		step, err := m.hosts.LayoutStep(ctx, s, block.ID, part.Pool.VGName, session)
		if err != nil {
			return err
		}
		return step.Run(ctx)
	}
	if part.Purpose != "apps" || m.apps == nil || part.PoolCapacity == nil {
		return errors.New("EDITOR_OWNER_PLAN_INVALID")
	}
	step, err := m.apps.LayoutStep(ctx, s, block.ID, part.Pool, *part.PoolCapacity)
	if err != nil {
		return err
	}
	return step.Run(ctx)
}
