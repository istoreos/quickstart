package inventory

import (
	"fmt"
	"os"
	"strings"
)

func (c *Collector) activities(s *Snapshot) {
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind != "md" {
			continue
		}
		r.Details = ensure(r.Details)
		base := "/sys/class/block/" + r.Details["kernelName"] + "/md/"
		for field, key := range map[string]string{"level": "mdLevel", "raid_disks": "mdRaidDevices", "component_size": "mdComponentKiB", "layout": "mdLayout", "degraded": "mdDegraded", "mismatch_cnt": "mdMismatchSectors", "array_state": "mdArrayState"} {
			if value, e := c.host.ReadFile(base + field); e == nil {
				r.Details[key] = strings.TrimSpace(string(value))
			}
		}
		raw, err := c.host.ReadFile(base + "sync_action")
		action := strings.TrimSpace(string(raw))
		// Nonredundant personalities have no sync_action attribute. Confirm
		// both the actual level and active array state before classifying this
		// as unsupported synchronization rather than a failed activity read.
		if os.IsNotExist(err) {
			level, levelErr := c.host.ReadFile(base + "level")
			state, stateErr := c.host.ReadFile(base + "array_state")
			value := strings.TrimSpace(string(level))
			active := strings.TrimSpace(string(state))
			if levelErr == nil && stateErr == nil && (value == "linear" || value == "raid0") && (active == "active" || active == "clean" || active == "read-auto" || active == "readonly" || active == "active-idle") {
				r.Details["mdActivityState"] = "fresh"
				r.Details["mdSyncAction"] = "idle"
				r.Details["mdSyncSupported"] = "false"
				r.Details["mdLevel"] = value
				r.Details["mdArrayState"] = active
				c.source(s, "md-activity:"+r.ID, nil)
				continue
			}
		}
		if err != nil || action == "" {
			r.Details["mdActivityState"] = "unknown"
			c.source(s, "md-activity:"+r.ID, fmt.Errorf("阵列内核活动尚未核实"))
			continue
		}
		r.Details["mdActivityState"] = "fresh"
		r.Details["mdSyncSupported"] = "true"
		r.Details["mdSyncAction"] = action
		if progress, e := c.host.ReadFile(base + "sync_completed"); e == nil {
			r.Details["mdSyncCompleted"] = strings.TrimSpace(string(progress))
		}
		c.source(s, "md-activity:"+r.ID, nil)
	}
}
