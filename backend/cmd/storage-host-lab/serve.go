package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"github.com/julienschmidt/httprouter"
)

func serve(reader *inventory.Collector, tasks *execution.Manager, service *hostapp.Service, layouts *purpose.Service) error {
	router := httprouter.New()
	storage.RegisterRoutes(router, reader)
	storage.RegisterHostRoutes(router, service)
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
			case "/cgi-bin/luci/istore/storage/v1/lighthost/plans/":
				if input.Kind != "resume" && !enrolled(s, input.ResourceID, map[string]bool{}) {
					http.Error(w, "enrolled destination required", 403)
					return
				}
			case "/cgi-bin/luci/istore/storage/v1/lighthost/apply/":
				invalid := len(input.Plan.Request.Targets) == 0
				for _, target := range input.Plan.Request.Targets {
					if !enrolled(s, target.ID, map[string]bool{}) {
						invalid = true
					}
				}
				if invalid {
					http.Error(w, "enrolled destination required", 403)
					return
				}
			case "/cgi-bin/luci/istore/storage/v1/submission/cancel/", "/cgi-bin/luci/istore/storage/v1/task/reconcile/":
			default:
				http.Error(w, "not a fixed harness operation", 403)
				return
			}
		}
		r.Header.Set("X-Forwarded-Sid", session())
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), true)))
	})
	server := http.Server{Addr: "127.0.0.1:9197", Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second}
	return server.ListenAndServe()
}
