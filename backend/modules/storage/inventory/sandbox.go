package inventory

import (
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// A pending boot association reserves the LV before it becomes a protected
// kernel root. It is an application consumer, not a new generic volume type.
func (c *Collector) sandboxClaims(s *Snapshot) {
	s.RootSandboxTask = ""
	if err := c.rootMaintenanceClaims(s); err != nil {
		defer func() { s.RootSandboxTask = "unknown" }()
	}
	if err := c.rootRestoreClaims(s); err != nil {
		defer func() { s.RootSandboxTask = "unknown" }()
	}
	raw, err := c.host.ReadFile(ownership.SandboxPath)
	if os.IsNotExist(err) {
		c.source(s, "root-sandbox", nil)
		return
	}
	var record ownership.SandboxRoot
	if err == nil {
		record, err = ownership.DecodeSandboxRoot(raw)
	}
	c.source(s, "root-sandbox", err)
	if err != nil {
		s.RootSandboxTask = "unknown"
		// Unknown authoritative reservations must never become an empty list of
		// consumers, including after restarting without a cached inventory.
		for i := range s.Sources {
			if s.Sources[i].ID == "applications" {
				s.Sources[i].ReadState = Unavailable
				s.Sources[i].LastError = "系统沙箱启动引用未核实，暂停存储修改"
			}
		}
		if c.last != nil {
			for i := range s.Resources {
				r := &s.Resources[i]
				old, ok := c.last.Resource(r.ID)
				if !ok {
					continue
				}
				for _, consumer := range old.Consumers {
					if strings.HasPrefix(consumer.ID, "app:sandbox:") {
						r.Consumers = append(r.Consumers, consumer)
						r.Details = ensure(r.Details)
						r.Details["rootSandboxClaim"] = "unknown"
					}
				}
			}
		}
		return
	}
	s.RootSandboxTask = record.TaskID
	rootID := "lv:" + record.Volume.UUID
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.ID != rootID && !(r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == rootID) {
			continue
		}
		r.Details = ensure(r.Details)
		r.Details["rootSandboxClaim"], r.Details["rootSandboxPhase"], r.Details["rootSandboxTask"] = record.Volume.ID, record.Phase, record.TaskID
		r.Consumers = append(r.Consumers, Consumer{ID: record.ConsumerID(), Purpose: "系统沙箱 · 启动与维护由沙箱模块管理"})
	}
}
