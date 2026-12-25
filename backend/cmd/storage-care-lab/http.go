package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/raid"
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/smart"
	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
	"github.com/istoreos/quickstart/backend/modules/storage/raidrestore"
	"github.com/istoreos/quickstart/backend/service"
	"github.com/julienschmidt/httprouter"
)

func fixtureUUIDs() map[string]bool {
	allowed := map[string]bool{}
	for _, name := range []string{"fixture.json", "fixture-4kn.json"} {
		raw, e := os.ReadFile(filepath.Join(toolsDir, name))
		if e != nil {
			continue
		}
		var f fixture
		if json.Unmarshal(raw, &f) == nil {
			uuid, e := mdadmconfig.NormalizeUUID(f.UUID)
			if e == nil {
				allowed[uuid] = true
			}
		}
	}
	return allowed
}
func serveCare(ctx context.Context) error {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	maint := maintenance.New(reader, tasks, maintenance.Native{Reader: reader}, maintenance.StatePath)
	restore := raidrestore.New(reader, tasks, raidrestore.Native{Reader: reader, ReadConfigured: service.RaidConfiguredArrays, SaveSelected: service.SaveSelectedRaidConfiguration})
	router := httprouter.New()
	storage.RegisterRoutes(router, reader)
	storage.RegisterTaskRoutes(router, tasks)
	storage.RegisterMaintenanceRoutes(router, maint)
	storage.RegisterRaidRestoreRoutes(router, restore)
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/discovery/", func(ctx context.Context, _ *http.Request) (any, error) {
		return map[string]any{"success": 0, "result": service.RaidDiscovery(ctx)}, nil
	})
	backend := &service.ServiceBackend{StorageMaintenance: maint}
	raid.RegisterRoutes(router, backend)
	smart.RegisterRoutes(router, backend)
	// This loopback harness deliberately substitutes authentication only. Every
	// device mutation is restricted to this task's verified enrolled ancestors.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			if r.Header.Get("X-Quickstart-Storage-Lab") != "3d0a" {
				http.Error(w, "fixture task header required", 403)
				return
			}
			raw, e := io.ReadAll(io.LimitReader(r.Body, 1024*1024+1))
			if e != nil || len(raw) > 1024*1024 {
				http.Error(w, "invalid fixture request", 400)
				return
			}
			var in struct {
				Path    string              `json:"path"`
				ID      string              `json:"id"`
				UUID    string              `json:"uuid"`
				Binding maintenance.Binding `json:"binding"`
				Preview maintenance.Preview `json:"preview"`
				Plan    execution.Plan      `json:"plan"`
			}
			if json.Unmarshal(raw, &in) != nil {
				http.Error(w, "invalid JSON", 400)
				return
			}
			allowed := false
			id := in.ID
			if in.Binding.ID != "" {
				id = in.Binding.ID
			}
			if in.Preview.Binding.ID != "" {
				id = in.Preview.Binding.ID
			}
			if id != "" {
				snapshot := reader.Snapshot(ctx, true)
				if target, ok := snapshot.Resource(id); ok {
					allowed = own(target, snapshot)
				}
			}
			if r.URL.Path == "/cgi-bin/luci/istore/raid/detail/" {
				snapshot := reader.Snapshot(ctx, true)
				for _, resource := range snapshot.Resources {
					if resource.Kind == "md" && resource.CurrentPath == in.Path && own(resource, snapshot) {
						allowed = true
					}
				}
			}
			if strings.Contains(r.URL.Path, "/raid/selected/") {
				uuid := in.UUID
				if uuid == "" {
					var p raidrestore.Parameters
					_ = json.Unmarshal(in.Plan.Request.Parameters, &p)
					uuid = p.UUID
				}
				uuid, e = mdadmconfig.NormalizeUUID(uuid)
				allowed = e == nil && fixtureUUIDs()[uuid]
			}
			if r.URL.Path == "/cgi-bin/luci/istore/storage/v1/submission/cancel/" {
				allowed = true
			}
			if !allowed {
				http.Error(w, "fixture refuses unowned mutation", 403)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		r.Header.Set("X-Forwarded-Sid", "m08-loopback-fixture-only")
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), r.Header.Get("X-Storage-Lab-Read-Only") != "1")))
	})
	server := http.Server{Addr: "127.0.0.1:9198", Handler: handler}
	go maint.Run(ctx)
	go func() { <-ctx.Done(); _ = server.Close() }()
	e := server.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
