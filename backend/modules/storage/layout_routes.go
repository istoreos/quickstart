package storage

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"github.com/julienschmidt/httprouter"
)

type layoutReader struct {
	Reader
	files    *ext4.Service
	apps     *lvm.Service
	purposes *purpose.Service
}

func (r layoutReader) Snapshot(ctx context.Context, force bool) inventory.Snapshot {
	return r.purposes.Describe(r.apps.Describe(r.files.Describe(r.Reader.Snapshot(ctx, force))))
}
func WithLayoutOperations(reader Reader, files *ext4.Service, apps *lvm.Service, purposes *purpose.Service) Reader {
	return layoutReader{reader, files, apps, purposes}
}

// Existing ordinary EXT4 and RAID wire contracts remain registered separately.
// This finite dispatcher signs only the selected production use case.
func RegisterLayoutRoutes(router *httprouter.Router, files *ext4.Service, apps *lvm.Service, purposes *purpose.Service) {
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/lvm/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageLVMPlanRequest, struct {
			Operations []lvm.Draft `json:"operations"`
		}](r)
		if err != nil {
			return nil, err
		}
		view, err := apps.Preflight(ctx, input.Operations, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(view), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/purpose/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StoragePurposeDraft, purpose.Draft](r)
		if err != nil {
			return nil, err
		}
		view, err := purposes.Preflight(ctx, input, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(view), err
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/layout/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorageModel[models.StorageApplyRequest, struct {
			Plan         execution.Plan `json:"plan"`
			Key          string         `json:"idempotencyKey"`
			Confirmation string         `json:"confirmation"`
			Acknowledged bool           `json:"acknowledged"`
		}](r)
		if err != nil {
			return nil, err
		}
		allowed := inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization")
		var task execution.Task
		switch input.Plan.Request.Action {
		case "unknown-initialize-gpt":
			task, err = files.ApplyUnknownInitialize(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, allowed)
		case "gpt-metadata-repair":
			task, err = files.ApplyGPTRepair(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, allowed)
		case "ordinary-editor-layout":
			task, err = files.ApplyEditor(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, allowed, r.Header.Get("X-Forwarded-Sid"))
		case "ordinary-ext4", "ordinary-filesystem":
			task, err = files.Apply(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, allowed)
		case "system-lvm":
			task, err = apps.Apply(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, allowed)
		case "purpose-layout":
			task, err = purposes.ApplyWithOwnerSession(ctx, input.Plan, input.Key, input.Confirmation, input.Acknowledged, allowed, r.Header.Get("X-Forwarded-Sid"))
		default:
			err = errors.New("LAYOUT_PLAN_TYPE_INVALID")
		}
		return storageResponse(task), err
	})
}
