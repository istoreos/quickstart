package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
	"net/http"
)

func RegisterDockerRoutes(router *httprouter.Router, service *dockerapp.Service) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/docker/", func(ctx context.Context, r *http.Request) (any, error) {
		return storageResponse(service.Status(ctx)), nil
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/docker/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageDockerappDraft, dockerapp.Draft](r)
		if err != nil {
			return nil, err
		}
		preview, err := service.Preflight(ctx, input, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(preview), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/docker/apply/", func(ctx context.Context, r *http.Request) (any, error) {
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
