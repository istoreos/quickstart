package inventory

import (
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (c *Collector) rootPointProtection(s *Snapshot) {
	raw, err := c.host.ReadFile(ownership.RootRecoveryPath)
	if os.IsNotExist(err) {
		c.source(s, "root-recovery", nil)
		return
	}
	var claims []ownership.RootPointClaim
	if err == nil {
		claims, err = ownership.RootPointClaims(raw)
	}
	c.source(s, "root-recovery", err)
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind != "lv" || r.Owner != "system" {
			continue
		}
		r.Details = ensure(r.Details)
		if err != nil {
			r.Details["recoveryFreezeState"] = "unknown"
			continue
		}
		for _, claim := range claims {
			if r.Identity.UUID == claim.Volume.UUID && (claim.FreezeState == "starting" || claim.FreezeState == "held" || claim.FreezeState == "unconfirmed") {
				r.Details["recoveryFreezeState"] = "unconfirmed"
			}
			if claim.SnapshotUUID == "" || claim.State == "deleted" || claim.State == "used" || r.Identity.UUID != claim.SnapshotUUID {
				continue
			}
			if r.Name != "qs_point_"+claim.ID || r.Details["vgUUID"] != claim.Pool.VGUUID || r.Details["pool_lv"] != claim.Pool.PoolName || r.Details["origin"] != claim.Volume.Name || r.Details["segtype"] != "thin" || !hasTag(r.Details["lv_tags"], claim.Pool.Tag) || !hasTag(r.Details["lv_tags"], "quickstart.point."+claim.ID) {
				continue
			}
			r.Protected = true
			r.Details["rootRecoveryPoint"], r.Details["rootRecoveryOrigin"] = claim.ID, claim.Volume.UUID
		}
	}
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind != "filesystem" || len(r.Parents) != 1 {
			continue
		}
		parent, ok := s.Resource(r.Parents[0])
		if ok && parent.Protected && parent.Details["rootRecoveryPoint"] != "" {
			r.Protected = true
			r.Details = ensure(r.Details)
			r.Details["rootRecoveryPoint"] = parent.Details["rootRecoveryPoint"]
		}
	}
}
