package storage

import (
	"context"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}

func RegisterRoutes(router *httprouter.Router, reader Reader) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/inventory/", func(ctx context.Context, r *http.Request) (any, error) {
		snapshot := inventory.ForRequest(ctx, reader.Snapshot(ctx, r.URL.Query().Get("refresh") == "1"))
		return storageResponse(snapshot), nil
	})
}
