package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/julienschmidt/httprouter"
)

func RegisterBackupRoutes(router *httprouter.Router, s *recovery.Backups) {
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/backups/", func(ctx context.Context, r *http.Request) (any, error) {
		v, e := s.Status(ctx)
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/backups/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageRecoveryBackupDraft, recovery.BackupDraft](r)
		if e != nil {
			return nil, e
		}
		v, e := s.Preview(ctx, d, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"), r.Header.Get("X-Forwarded-Sid"))
		return storageResponse(v), e
	})
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/backups/restore/plans/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageRecoveryRestoreDraft, recovery.RestoreDraft](r)
		if e != nil {
			return nil, e
		}
		v, e := s.PreviewRestore(ctx, d, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(v), e
	})
	for _, restore := range []bool{false, true} {
		path := "/cgi-bin/luci/istore/storage/v1/backups/apply/"
		if restore {
			path = "/cgi-bin/luci/istore/storage/v1/backups/restore/apply/"
		}
		httpapi.PostJSON(router, path, func(ctx context.Context, r *http.Request) (any, error) {
			d, e := decodeStorageModel[models.StorageApplyRequest, struct {
				Plan         execution.Plan `json:"plan"`
				Key          string         `json:"idempotencyKey"`
				Confirmation string         `json:"confirmation"`
				Acknowledged bool           `json:"acknowledged"`
			}](r)
			if e != nil {
				return nil, e
			}
			allowed := inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization")
			var task execution.Task
			if restore {
				task, e = s.ApplyRestore(ctx, d.Plan, d.Key, d.Confirmation, d.Acknowledged, allowed)
			} else {
				task, e = s.Apply(ctx, d.Plan, d.Key, d.Confirmation, d.Acknowledged, allowed, r.Header.Get("X-Forwarded-Sid"))
			}
			return storageResponse(task), e
		})
	}
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/backups/cancel/", func(ctx context.Context, r *http.Request) (any, error) {
		d, e := decodeStorageModel[models.StorageIDRequest, struct {
			ID string `json:"id"`
		}](r)
		if e != nil {
			return nil, e
		}
		e = s.Cancel(d.ID, inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(map[string]bool{"requested": e == nil}), e
	})
}
