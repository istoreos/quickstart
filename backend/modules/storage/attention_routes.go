package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
)

func RegisterAttentionRoutes(router *httprouter.Router, s *attention.Service, tasks attention.TaskReader) {
	allowed := func(ctx context.Context) bool {
		return inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization")
	}
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/attention/", func(ctx context.Context, r *http.Request) (any, error) {
		v, e := s.State()
		return storageResponse(v), e
	})
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/diagnostics/", func(ctx context.Context, r *http.Request) (any, error) {
		v, e := s.Diagnostics(ctx, tasks)
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/attention/read/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageIDRequest, struct {
			ID string `json:"id"`
		}](r)
		if e != nil {
			return nil, e
		}
		if e = s.MarkRead(ctx, in.ID, allowed(ctx)); e != nil {
			return nil, e
		}
		v, e := s.State()
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/attention/alias/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageAttentionAlias, attention.Alias](r)
		if e != nil {
			return nil, e
		}
		if e = s.SaveAlias(ctx, in.Binding, in.Name, allowed(ctx)); e != nil {
			return nil, e
		}
		v, e := s.State()
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/attention/channel/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageAttentionChannelUpdate, attention.ChannelUpdate](r)
		if e != nil {
			return nil, e
		}
		if e = s.Configure(ctx, in, allowed(ctx)); e != nil {
			return nil, e
		}
		v, e := s.State()
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/attention/test/", func(ctx context.Context, r *http.Request) (any, error) {
		id, e := s.Test(ctx, allowed(ctx))
		return storageResponse(map[string]string{"id": id}), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/attention/retry/", func(ctx context.Context, r *http.Request) (any, error) {
		in, e := decodeCompatibleStorageModel[models.StorageIDRequest, struct {
			ID string `json:"id"`
		}](r)
		if e != nil {
			return nil, e
		}
		if e = s.Retry(ctx, in.ID, allowed(ctx)); e != nil {
			return nil, e
		}
		v, e := s.State()
		return storageResponse(v), e
	})
}
