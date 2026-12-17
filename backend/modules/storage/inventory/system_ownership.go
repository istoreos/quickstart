package inventory

import (
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func hasTag(raw, tag string) bool {
	for _, value := range strings.Split(raw, ",") {
		if strings.TrimSpace(value) == tag {
			return true
		}
	}
	return false
}

func (c *Collector) blockMatches(path string, r Resource) bool {
	if path == "" || r.Kind == "filesystem" {
		return false
	}
	if r.CurrentPath == path {
		return true
	}
	if host, ok := c.host.(interface{ BlockDeviceKey(string) string }); ok {
		key := host.BlockDeviceKey(path)
		return key != "" && key == r.Details["majorMinor"]
	}
	return false
}
func sourceProof(s Snapshot, r Resource, p ownership.Source) bool {
	if !r.Identity.Reliable || r.ReadState != Fresh || r.Capacity.BlockBytes == nil || *r.Capacity.BlockBytes != p.Bytes || r.Details["logicalSectorBytes"] != p.Sector {
		return false
	}
	current := ownership.Source{Key: r.Identity.Key, Bytes: *r.Capacity.BlockBytes, Sector: r.Details["logicalSectorBytes"]}
	if p.ParentKey == "" {
		return r.Kind == "disk" && len(r.Parents) == 0 && ownership.MatchesRegisteredSource(p, current)
	}
	if r.Kind != "partition" || len(r.Parents) != 1 || r.Extent == nil || r.Extent.StartSector != p.Start || r.Extent.LengthSectors != p.Length || r.Extent.LogicalSectorBytes != p.Sector {
		return false
	}
	parent, ok := s.Resource(r.Parents[0])
	if !ok || !parent.Identity.Reliable || parent.ReadState != Fresh {
		return false
	}
	current.ParentKey, current.Start, current.Length = parent.Identity.Key, r.Extent.StartSector, r.Extent.LengthSectors
	return ownership.MatchesRegisteredSource(p, current)
}

func (c *Collector) systemOwners(s *Snapshot, pvs, vgs, lvs []map[string]any) map[string]ownership.Pool {
	result := map[string]ownership.Pool{}
	raw, err := c.host.ReadFile(ownership.Path)
	if os.IsNotExist(err) {
		c.source(s, "system-ownership", nil)
		return result
	}
	var registry ownership.Registry
	if err == nil {
		registry, err = ownership.Decode(raw)
	}
	c.source(s, "system-ownership", err)
	if err != nil {
		return result
	}
	for _, pool := range registry.Pools {
		if pool.PVUUID == "" || pool.VGUUID == "" {
			continue
		}
		matchingPV := ""
		count := 0
		uuidCount := 0
		for _, pv := range pvs {
			if text(pv["pv_uuid"]) == pool.PVUUID {
				uuidCount++
			}
			if text(pv["vg_uuid"]) == pool.VGUUID {
				count++
				if text(pv["pv_uuid"]) == pool.PVUUID {
					matchingPV = c.host.Resolve(text(pv["pv_name"]))
				}
			}
		}
		if count != 1 || uuidCount != 1 || matchingPV == "" {
			continue
		}
		proved := false
		for _, r := range s.Resources {
			if c.blockMatches(matchingPV, r) && sourceProof(*s, r, pool.Source) {
				proved = true
			}
		}
		if !proved {
			continue
		}
		vgMatches := 0
		for _, vg := range vgs {
			if text(vg["vg_uuid"]) == pool.VGUUID && text(vg["vg_name"]) == pool.VGName && hasTag(text(vg["vg_tags"]), pool.Tag) {
				vgMatches++
			}
		}
		if vgMatches != 1 {
			continue
		}
		if pool.PoolUUID != "" {
			matches := 0
			for _, lv := range lvs {
				if text(lv["vg_uuid"]) == pool.VGUUID && text(lv["lv_uuid"]) == pool.PoolUUID && text(lv["lv_name"]) == pool.PoolName && text(lv["segtype"]) == "thin-pool" && hasTag(text(lv["lv_tags"]), pool.Tag) {
					matches++
				}
			}
			if matches != 1 {
				continue
			}
		}
		result[pool.VGUUID] = pool
	}
	return result
}
