package purpose

import (
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (m *Service) Describe(s inventory.Snapshot) inventory.Snapshot {
	for i, r := range s.Resources {
		if r.Kind != "disk" && r.Kind != "partition" && r.Kind != "unallocated-range" {
			continue
		}
		_, _, _, err := sourceGeometry(s, r)
		if err == nil {
			_, err = writeguard.Evaluate(s, writeguard.Request{Action: "purpose-layout", Targets: []writeguard.Target{{ID: r.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}, true)
		}
		op := inventory.Operation{Name: "prepare-purpose-layout", Allowed: err == nil, Reasons: []inventory.Reason{}}
		if err != nil {
			code := "PURPOSE_UNAVAILABLE"
			if denial, ok := err.(*writeguard.Denial); ok {
				code = denial.Code
			}
			op.Reasons = append(op.Reasons, inventory.Reason{Code: code, Message: err.Error()})
		}
		s.Resources[i].Operations = append(s.Resources[i].Operations, op)
	}
	return s
}
