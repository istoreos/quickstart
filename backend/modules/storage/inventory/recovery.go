package inventory

import (
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (c *Collector) recoveryProtection(s *Snapshot) {
	raw, e := c.host.ReadFile(ownership.RecoveryPath)
	if os.IsNotExist(e) {
		c.source(s, "system-recovery", nil)
		return
	}
	var states map[string]string
	if e == nil {
		states, e = ownership.FreezeProtection(raw)
	}
	c.source(s, "system-recovery", e)
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind != "lv" || r.Owner != "system" {
			continue
		}
		r.Details = ensure(r.Details)
		if e != nil {
			r.Details["recoveryFreezeState"] = "unknown"
		} else if state := states[r.Identity.UUID]; state != "" {
			r.Details["recoveryFreezeState"] = state
		}
	}
}
