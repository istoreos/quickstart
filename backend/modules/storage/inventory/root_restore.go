package inventory

import (
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"os"
)

// Keep a partial root reserved even if its original association is missing.
// Unknown intent never turns into an empty set of consumers after a restart.
func (c *Collector) rootRestoreClaims(s *Snapshot) error {
	raw, err := c.host.ReadFile(ownership.RootRestorePath)
	if os.IsNotExist(err) {
		c.source(s, "root-restore", nil)
		return nil
	}
	var claim ownership.RestoreReservation
	if err == nil {
		claim, err = ownership.DecodeRestoreReservation(raw)
	}
	c.source(s, "root-restore", err)
	if err != nil {
		for i := range s.Sources {
			if s.Sources[i].ID == "applications" {
				s.Sources[i].ReadState = Unavailable
				s.Sources[i].LastError = "根恢复意图未核实，暂停存储修改"
			}
		}
		return err
	}
	if claim.Phase == "done" {
		return nil
	}
	id := "lv:" + claim.Root.Volume.UUID
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.ID != id && !(r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == id) {
			continue
		}
		r.Details = ensure(r.Details)
		r.Details["rootRestoreTask"], r.Details["rootRestorePhase"] = claim.TaskID, claim.Phase
		r.Consumers = append(r.Consumers, Consumer{ID: claim.Root.ConsumerID(), Purpose: "系统沙箱恢复尚未结束 · 由所属模块核对"})
	}
	return nil
}
