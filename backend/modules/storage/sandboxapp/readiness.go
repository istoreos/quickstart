package sandboxapp

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Readiness uses the supplied cached snapshot. Actual preflight and every
// writing phase retain the fresh-source Check and native protection checks.
type SnapshotPreparation interface {
	CheckSnapshot(context.Context, inventory.Snapshot, inventory.Resource, inventory.Resource) (string, error)
}

func readinessReason(err error) string {
	if err == nil {
		return ""
	}
	if strings.Contains(err.Error(), ": ") {
		return err.Error()
	}
	return "SANDBOX_PREREQUISITES_UNVERIFIED: 沙箱来源、原卷或启动条件尚未核实；保留原卷和任务"
}

func (n Service) candidateStartup(ctx context.Context, s inventory.Snapshot, registry ownership.Registry, volume ownership.Volume, current Current) error {
	checker, ok := n.Preparation.(SnapshotPreparation)
	if !ok || n.Tasks == nil {
		return errors.New(BootUnavailable)
	}
	if _, ok := n.Preparation.(Activation); !ok {
		return errors.New(BootUnavailable)
	}
	base, ok := s.Resource(current.ResourceID)
	if !ok {
		return errors.New("SANDBOX_BASE_UNKNOWN")
	}
	for _, pool := range registry.Pools {
		if pool.ID != volume.PoolID {
			continue
		}
		facts, err := lvm.InspectRegisteredVolume(s, pool, volume)
		if err != nil {
			return err
		}
		if facts.PV.Protected || facts.PV.ReadOnly {
			return errors.New("SANDBOX_SOURCE_PROTECTED: 此卷的启动来源受系统保护或为只读，不能用于初始化沙箱")
		}
		firmware, err := checker.CheckSnapshot(ctx, s, facts.PV, base)
		if err != nil {
			return err
		}
		if len(firmware) != 64 || strings.Trim(firmware, "0123456789abcdef") != "" {
			return errors.New("SANDBOX_FIRMWARE_ID_UNKNOWN")
		}
		return nil
	}
	return errors.New("SANDBOX_POOL_OWNER_UNKNOWN")
}

func rawCandidate(s inventory.Snapshot, v ownership.Volume) bool {
	if v.Purpose != "generic" || v.Initialization != "raw" || v.State != "ready" || v.UUID == "" || v.InitialAlias != "" {
		return false
	}
	lv, found := s.Resource("lv:" + v.UUID)
	if !found || lv.Owner != "system" || lv.Filesystem != "" {
		return false
	}
	for _, resource := range s.Resources {
		if resource.Kind == "filesystem" {
			for _, parent := range resource.Parents {
				if parent == "lv:"+v.UUID {
					return false
				}
			}
		}
	}
	return true
}
