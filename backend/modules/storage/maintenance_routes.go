package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
	"github.com/julienschmidt/httprouter"
)

func RegisterMaintenanceRoutes(router *httprouter.Router, s *maintenance.Service) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/", func(ctx context.Context, r *http.Request) (any, error) {
		result, e := s.State()
		return storageResponse(result), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/acknowledge/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageAcknowledgeRequest, struct {
			ID       string `json:"id"`
			Identity string `json:"identity"`
		}](r)
		if e != nil {
			return nil, e
		}
		e = s.AcknowledgeUnknown(ctx, in.ID, in.Identity, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(map[string]bool{"acknowledged": e == nil}), e
	})

	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/refresh/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageIDRequest, struct {
			ID string `json:"id"`
		}](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Refresh(ctx, in.ID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageMaintenanceRequest, struct {
			ID     string `json:"id"`
			Action string `json:"action"`
		}](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Preview(ctx, in.ID, in.Action, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageMaintenanceApply, maintenance.Apply](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Apply(ctx, in, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/schedules/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageMaintenanceSchedule, maintenance.Schedule](r)
		if e != nil {
			return nil, e
		}
		v, e := s.SaveSchedule(ctx, in, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
}
