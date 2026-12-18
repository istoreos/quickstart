package inventory

import (
	"encoding/json"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

func (SystemHost) MaintenanceActivity() ([]byte, error) {
	var value json.RawMessage
	return (statefile.Store{Path: "/etc/quickstart/storage/maintenance.json", Limit: 512 * 1024}).Load(&value)
}
func (c *Collector) maintenance(s *Snapshot) {
	host, ok := c.host.(interface{ MaintenanceActivity() ([]byte, error) })
	if !ok {
		return
	}
	raw, e := host.MaintenanceActivity()
	var state struct {
		Version       int  `json:"version"`
		PendingLegacy bool `json:"pendingLegacy"`
		Active        []struct {
			Binding struct {
				ID       string   `json:"id"`
				Identity string   `json:"identity"`
				Physical []string `json:"physical"`
			} `json:"binding"`
		} `json:"active"`
	}
	if e == nil && raw != nil {
		e = json.Unmarshal(raw, &state)
		if e == nil && (state.Version != 1 || state.Active == nil || len(state.Active) > 32) {
			e = errors.New("维护占用记录无法核实")
		}
	}
	c.source(s, "maintenance", e)
	for i := range s.Resources {
		r := &s.Resources[i]
		r.Details = ensure(r.Details)
		if e != nil || state.PendingLegacy {
			r.Details["maintenanceBusy"] = "unknown"
			continue
		}
		for _, a := range state.Active {
			for _, id := range a.Binding.Physical {
				if id == r.ID+"|"+r.Identity.Key {
					r.Details["maintenanceBusy"] = "active"
					r.Consumers = append(r.Consumers, Consumer{ID: "maintenance:" + a.Binding.ID, Purpose: "设备维护或请求接收结果待核实，暂停并发存储修改"})
				}
			}
		}
	}
}
