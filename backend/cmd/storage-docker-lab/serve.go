package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
)

func serve(reader *inventory.Collector, tasks *execution.Manager, service *dockerapp.Service) error {
	router := httprouter.New()
	storage.RegisterRoutes(router, reader)
	storage.RegisterDockerRoutes(router, service)
	storage.RegisterTaskRoutes(router, tasks)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			if r.Method != "POST" || r.Header.Get("X-Quickstart-Storage-Lab") != "3d0a" {
				http.Error(w, "isolated harness requires task header", 403)
				return
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, 512*1024+1))
			if err != nil || len(raw) > 512*1024 {
				http.Error(w, "body limit", 400)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var input struct {
				Kind       string         `json:"kind"`
				ResourceID string         `json:"resourceId"`
				Plan       execution.Plan `json:"plan"`
			}
			if json.Unmarshal(raw, &input) != nil {
				http.Error(w, "invalid input", 400)
				return
			}
			s := reader.Snapshot(r.Context(), true)
			switch r.URL.Path {
			case "/cgi-bin/luci/istore/storage/v1/docker/plans/":
				if input.Kind != "resume" && !enrolled(s, input.ResourceID, map[string]bool{}) {
					http.Error(w, "enrolled destination required", 403)
					return
				}
			case "/cgi-bin/luci/istore/storage/v1/docker/apply/":
				if len(input.Plan.Request.Targets) != 1 || !enrolled(s, input.Plan.Request.Targets[0].ID, map[string]bool{}) {
					http.Error(w, "enrolled destination required", 403)
					return
				}
			case "/cgi-bin/luci/istore/storage/v1/submission/cancel/", "/cgi-bin/luci/istore/storage/v1/task/reconcile/":
			default:
				http.Error(w, "not a fixed harness operation", 403)
				return
			}
		}
		r.Header.Set("X-Forwarded-Sid", "isolated-m06-enrolled-images")
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), true)))
	})
	server := http.Server{Addr: "127.0.0.1:9196", Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second}
	return server.ListenAndServe()
}
