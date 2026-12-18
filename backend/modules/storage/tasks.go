package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
	"net/http"
	"os"
)

func RegisterTaskRoutes(router *httprouter.Router, manager *execution.Manager) {
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/submission/cancel/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageKeyRequest, struct {
			Key string `json:"key"`
		}](r)
		if err != nil {
			return nil, err
		}
		task, err := manager.CancelUnaccepted(input.Key, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(task), err
	})
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/tasks/", func(ctx context.Context, r *http.Request) (any, error) {
		tasks, err := manager.List()
		return storageResponse(tasks), err
	})
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/task/", func(ctx context.Context, r *http.Request) (any, error) {
		task, err := manager.Get(r.URL.Query().Get("id"))
		return storageResponse(task), err
	})
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/task-by-key/", func(ctx context.Context, r *http.Request) (any, error) {
		task, err := manager.LookupKey(r.URL.Query().Get("key"))
		if os.IsNotExist(err) {
			return storageResponse(map[string]any{"state": "not-found"}), nil
		}
		if err != nil {
			return nil, err
		}
		return storageResponse(map[string]any{"state": "found", "task": task}), nil
	})

	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/task/reconcile/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeCompatibleStorageModel[models.StorageReconcileRequest, struct {
			ID          string `json:"id"`
			Acknowledge bool   `json:"acknowledge"`
		}](r)
		if err != nil {
			return nil, err
		}
		task, err := manager.Reconcile(ctx, input.ID, input.Acknowledge, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(task), err
	})
}
