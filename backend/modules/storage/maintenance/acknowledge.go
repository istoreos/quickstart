package maintenance

import (
	"context"
	"errors"
	"slices"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Acknowledgement ends tracking only after a real idle read under the host
// lease. It never changes the old task verdict or invents completion evidence.
func (s *Service) AcknowledgeUnknown(ctx context.Context, id, identity string, allowed bool) error {
	if !allowed {
		return errors.New("PERMISSION_DENIED")
	}
	return s.tasks.WithHostLease(ctx, func(ctx context.Context) error {
		r, b, e := bind(s.reader.Snapshot(ctx, true), id)
		if e != nil {
			return e
		}
		if b.Identity != identity {
			return errors.New("MAINTENANCE_CONFIRMATION_REQUIRED")
		}
		st, e := s.State()
		if e != nil {
			return e
		}
		found := false
		for _, a := range st.Active {
			if same(a.Binding, b) {
				found = true
			}
		}
		if !found {
			return errors.New("MAINTENANCE_TRACKING_MISSING")
		}
		report, e := s.provider.Read(ctx, r)
		if e != nil {
			return e
		}
		if !idleProof(r, report) {
			return errors.New("MAINTENANCE_CURRENT_IDLE_NOT_VERIFIED")
		}
		report.State = "unknown"
		report.Message = "已核实设备当前无维护并结束跟踪；原维护结果仍未知，未改判成功"
		return s.update(func(st *State) error {
			st.Active = slices.DeleteFunc(st.Active, func(a Active) bool { return same(a.Binding, b) })
			sample(st, b, report)
			event(st, b.ID, "unknown", report.Message, "")
			return nil
		})
	})
}
func idleProof(r inventory.Resource, report Report) bool {
	if r.Kind == "md" {
		return report.Action == "idle" && report.Degraded != nil
	}

	return terminal(report.SelfState) && report.OfflineState != "running" && report.OfflineState != "" && report.State != "sleeping"
}
