package inventory

import (
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (c *Collector) rootMaintenanceClaims(s *Snapshot) error {
	raw, err := c.host.ReadFile(ownership.RootMaintenancePath)
	if os.IsNotExist(err) {
		c.source(s, "root-maintenance", nil)
		return nil
	}
	var claim ownership.MaintenanceReservation
	if err == nil {
		claim, err = ownership.DecodeMaintenanceReservation(raw)
	}
	if err == nil && claim.Action == "release" && claim.Phase == "done" {
		if trusted, ok := c.host.(interface{ RootMaintenanceReleased([]byte) (bool, error) }); ok {
			var released bool
			released, err = trusted.RootMaintenanceReleased(raw)
			if err == nil && released {
				c.source(s, "root-maintenance", nil)
				return nil
			}
		}
	}
	c.source(s, "root-maintenance", err)
	if err != nil {
		for i := range s.Sources {
			if s.Sources[i].ID == "applications" {
				s.Sources[i].ReadState = Unavailable
				s.Sources[i].LastError = "沙箱维护意图未核实，暂停存储修改"
			}
		}
		return err
	}
	// Even done exit retains the association. Only a separately verified release
	// may remove it; absence of the ordinary RootStore is never such evidence.
	s.RootSandboxTask = claim.Root.TaskID
	id := "lv:" + claim.Root.Volume.UUID
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.ID != id && !(r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == id) {
			continue
		}
		r.Details = ensure(r.Details)
		r.Details["rootMaintenanceTask"], r.Details["rootMaintenancePhase"] = claim.TaskID, claim.Phase
		r.Details["rootSandboxClaim"], r.Details["rootSandboxTask"], r.Details["rootSandboxPhase"] = claim.Root.Volume.ID, claim.Root.TaskID, claim.Root.Phase
		r.Consumers = append(r.Consumers, Consumer{ID: claim.Root.ConsumerID(), Purpose: "系统沙箱维护与保留关联 · 由所属模块核对"})
	}
	return nil
}
