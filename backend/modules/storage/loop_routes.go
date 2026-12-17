package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/loopdisk"
	"github.com/julienschmidt/httprouter"
	"net/http"
)

func RegisterLoopRoutes(router *httprouter.Router, service *loopdisk.Service) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/loops/", func(ctx context.Context, r *http.Request) (any, error) {
		return storageResponse(service.Status(ctx)), nil
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/loops/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageLoopdiskDraft, loopdisk.Draft](r)
		if e != nil {
			return nil, e
		}
		p, e := service.Preflight(ctx, d, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(p), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/loops/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if e != nil {
			return nil, e
		}
		task, e := service.Apply(ctx, d.Plan, d.Key, d.Confirmation, d.Acknowledged, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(task), e
	})
}
