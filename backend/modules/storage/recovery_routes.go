package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/julienschmidt/httprouter"
)

func RegisterRecoveryRoutes(router *httprouter.Router, s *recovery.Service) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/recovery/", func(ctx context.Context, r *http.Request) (any, error) {
		return storageResponse(s.Status(ctx, r.Header.Get("X-Forwarded-Sid"))), nil
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/recovery/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageRecoveryDraft, recovery.Draft](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Preview(ctx, d, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"), r.Header.Get("X-Forwarded-Sid"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/recovery/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Apply(ctx, d.Plan, d.Key, d.Confirmation, d.Acknowledged, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"), r.Header.Get("X-Forwarded-Sid"))
		return storageResponse(v), e
	})
}

// The display route only observes; owning signed write routes are registered
// separately and retain the root-only service policy.
func RegisterRootPointStatusRoute(router *httprouter.Router, monitor *recovery.RootPointMonitor) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/points/", func(ctx context.Context, r *http.Request) (any, error) {
		return storageResponse(monitor.Status()), nil
	})
}

func RegisterRootPointRoutes(router *httprouter.Router, s *recovery.RootService) {
	RegisterRootPointStatusRoute(router, s.Monitor)
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/points/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		d, err := decodeStorageModel[models.StorageRecoveryDraft, recovery.Draft](r)
		if err != nil {
			return nil, err
		}
		preview, err := s.Preview(ctx, d, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"), r.Header.Get("X-Forwarded-Sid"))
		return storageResponse(preview), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/points/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		d, err := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if err != nil {
			return nil, err
		}
		task, err := s.Apply(ctx, d.Plan, d.Key, d.Confirmation, d.Acknowledged, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"), r.Header.Get("X-Forwarded-Sid"))
		return storageResponse(task), err
	})
}
