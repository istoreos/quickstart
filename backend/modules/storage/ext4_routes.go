package storage

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/istoreos/quickstart/backend/models"
	"io"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
)

type ext4Reader struct {
	Reader
	planner *ext4.Service
}

func (r ext4Reader) Snapshot(ctx context.Context, force bool) inventory.Snapshot {
	return r.planner.Describe(r.Reader.Snapshot(ctx, force))
}
func WithOrdinaryOperations(reader Reader, planner *ext4.Service) Reader {
	return ext4Reader{reader, planner}
}
func decodeStorage[T any](r *http.Request) (T, error) {
	var input T
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 512*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return input, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return input, errors.New("仅接受一份JSON请求")
	}
	return input, nil
}
func RegisterEXT4Routes(router *httprouter.Router, planner *ext4.Service) {
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/unknown-initialize/preview/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageResourceRequest, struct {
			ResourceID string `json:"resourceId"`
		}](r)
		if err != nil {
			return nil, err
		}
		result, err := planner.PreflightUnknownInitialize(ctx, input.ResourceID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(result), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/gpt-diagnostics/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageResourceRequest, struct {
			ResourceID string `json:"resourceId"`
		}](r)
		if err != nil {
			return nil, err
		}
		result, err := planner.GPTRepairDiagnostics(ctx, input.ResourceID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(result), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/gpt-health/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageResourceRequest, struct {
			ResourceID string `json:"resourceId"`
		}](r)
		if err != nil {
			return nil, err
		}
		result, err := planner.GPTRepairHealth(ctx, input.ResourceID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(result), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/gpt-repair/preview/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageResourceRequest, struct {
			ResourceID string `json:"resourceId"`
		}](r)
		if err != nil {
			return nil, err
		}
		result, err := planner.PreflightGPTRepair(ctx, input.ResourceID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(result), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageEditorPlanRequest, struct {
			Ready      execution.Plan     `json:"ready"`
			Operations []ext4.EditorDraft `json:"operations"`
		}](r)
		if err != nil {
			return nil, err
		}
		result, err := planner.PreflightEditor(ctx, input.Ready, input.Operations, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(result), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/inspect/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageExt4EditorScope, ext4.EditorScope](r)
		if err != nil {
			return nil, err
		}
		result, err := planner.InspectEditor(ctx, input, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(result), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/editor/mount-point/", func(ctx context.Context, r *http.Request) (any, error) {
		if !inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization") {
			return nil, errors.New("PERMISSION_DENIED")
		}
		input, err := decodeStorageModel[models.StorageResourceRequest, struct {
			ResourceID string `json:"resourceId"`
		}](r)
		if err != nil {
			return nil, err
		}
		path, err := planner.RecommendedMount(ctx, input.ResourceID)
		return storageResponse(map[string]string{"mountPoint": path}), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageOrdinaryPlanRequest, struct {
			Operations []ext4.Draft `json:"operations"`
		}](r)
		if err != nil {
			return nil, err
		}
		preview, err := planner.Preflight(ctx, input.Operations, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(preview), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/plans/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if err != nil {
			return nil, err
		}
		task, err := planner.Apply(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(task), err
	})
}
