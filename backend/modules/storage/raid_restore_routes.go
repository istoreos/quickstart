package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidrestore"
	"github.com/julienschmidt/httprouter"
)

func RegisterRaidRestoreRoutes(router *httprouter.Router, s *raidrestore.Service) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/selected/", func(ctx context.Context, r *http.Request) (any, error) {
		return storageResponse(s.Discover(ctx)), nil
	})
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/replacement/", func(ctx context.Context, r *http.Request) (any, error) {
		v, e := s.Replacement(ctx, r.URL.Query().Get("array"), r.URL.Query().Get("candidate"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/selected/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeStorageModel[models.StorageRAIDSelectedRequest, struct {
			UUID string `json:"uuid"`
		}](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Preview(ctx, in.UUID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/selected/apply/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeStorageModel[models.StorageRAIDSelectedApplyRequest, struct {
			Plan    execution.Plan `json:"plan"`
			Key     string         `json:"key"`
			Confirm string         `json:"confirm"`
		}](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Apply(ctx, in.Plan, in.Key, in.Confirm, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
}
