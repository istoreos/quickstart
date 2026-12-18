package service

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/models"
	smartconfig "github.com/istoreos/quickstart/backend/modules/smart/config"
)

// The server lifetime owns this loop. Router construction and browser requests
// do not start goroutines. Existing smartd schedules migrate under the same
// lease before this scheduler is allowed to execute them.
func (b *ServiceBackend) RunStorageMaintenance(ctx context.Context) {
	if b.StorageMaintenance == nil {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		err := b.StorageMaintenance.WithLease(ctx, func(ctx context.Context) error {
			raw, e := os.ReadFile("/etc/smartd.conf")
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			legacy := false
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "#") && strings.Contains(line, " -s ") {
					legacy = true
				}
			}
			st, e := b.StorageMaintenance.State()
			if e != nil {
				return e
			}
			if st.PendingLegacy {
				return nil
			}
			model := smartconfig.ParseSmartConfig(string(raw), CheckAppIsRunning("smartd"))
			if legacy || (len(st.DevicePreferences) == 0 && len(model.Devices) > 0) {
				req := models.SmartConfigRequest{Global: model.Global, Devices: model.Devices, Tasks: model.Tasks}
				if e = smartconfig.Validate(&req); e != nil {
					return e
				}
				return b.StorageMaintenance.ConfigureLegacy(ctx, req, func() error { return smartSetConfig(ctx, &req) })
			}
			if e = b.StorageMaintenance.ProjectLegacy(ctx, model); e != nil {
				return e
			}
			req := models.SmartConfigRequest{Global: model.Global, Devices: model.Devices, Tasks: model.Tasks}
			rendered := strings.Join(smartconfig.RenderSmartdConfig(&req), "\n") + "\n"
			if rendered != string(raw) {
				return smartSetConfig(ctx, &req)
			}
			return nil
		})
		if err != nil {
			l.Debugln("storage SMART config reconciliation deferred", err)
		}
		if err = b.StorageMaintenance.Tick(ctx, time.Now().UTC()); err != nil {
			l.Debugln("storage maintenance deferred", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
