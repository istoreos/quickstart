package server

import (
	"context"
	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/service"
	"github.com/julienschmidt/httprouter"
	"net/http"
)

func registerStorageRaidDiscoveryRoute(router *httprouter.Router) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/discovery/", func(ctx context.Context, _ *http.Request) (any, error) {
		return models.StorageSuccessResponse{Success: 0, Result: service.RaidDiscovery(ctx)}, nil
	})
}
