package ext4

import (
	"context"
	"errors"
	"regexp"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// LayoutSteps reuses the ordinary EXT4 workflow for a proven new partition.
// It never submits a nested task or obtains a second storage lease.
func (m *Service) LayoutSteps(ctx context.Context, s inventory.Snapshot, resourceID, mount, fsUUID string) ([]execution.Step, error) {
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`).MatchString(fsUUID) {
		return nil, errors.New("LAYOUT_FILESYSTEM_UUID_INVALID")
	}
	r, ok := s.Resource(resourceID)
	if !ok || r.Kind != "partition" || r.Filesystem != "" {
		return nil, errors.New("LAYOUT_EMPTY_PARTITION_REQUIRED")
	}
	req, _, err := m.compile(ctx, s, []Draft{{Kind: "format-ext4", ResourceID: resourceID, MountPoint: mount}}, true)
	if err != nil {
		return nil, err
	}
	p, err := decodeParameters(execution.Plan{Request: req})
	if err != nil {
		return nil, err
	}
	p.Operations[0].FSUUID = fsUUID
	p.Operations[0].UsageRevision = s.UsageRevision
	if err = m.provider.CheckMount(ctx, MountIntent{UUID: fsUUID, Source: r.CurrentPath, Target: mount}); err != nil {
		return nil, err
	}
	return m.build(p)
}
