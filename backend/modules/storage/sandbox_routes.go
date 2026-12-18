package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/julienschmidt/httprouter"
)

func RegisterSandboxRoutes(router *httprouter.Router, service sandboxapp.Service) {
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/maintenance/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageSandboxappMaintenanceDraft, sandboxapp.MaintenanceDraft](r)
		if err != nil {
			return nil, err
		}
		preview, err := service.PreflightMaintenance(ctx, input, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(preview), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/maintenance/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if err != nil {
			return nil, err
		}
		task, err := service.ApplyMaintenance(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(task), err
	})
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/", func(ctx context.Context, _ *http.Request) (any, error) {
		return storageResponse(service.Status(ctx)), nil
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageSandboxappDraft, sandboxapp.Draft](r)
		if err != nil {
			return nil, err
		}
		preview, err := service.Preflight(ctx, input, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(preview), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/sandbox/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if err != nil {
			return nil, err
		}
		task, err := service.Apply(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(task), err
	})
}
