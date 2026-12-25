package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"github.com/julienschmidt/httprouter"
)

func enrolledAncestry(s inventory.Snapshot, id string) bool {
	visiting := map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] {
			return false
		}
		visiting[id] = true
		defer delete(visiting, id)
		r, ok := s.Resource(id)
		if !ok || !r.Identity.Reliable {
			return false
		}
		if r.Kind == "disk" {
			return r.Details["blockType"] == "loop" && strings.HasPrefix(r.Identity.Key, "test-image:")
		}
		if len(r.Parents) == 0 {
			return false
		}
		for _, parent := range r.Parents {
			if !visit(parent) {
				return false
			}
		}
		return true
	}
	return visit(id)
}
func serveLayout() error {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-browser-tasks-3d0a")
	files := ext4.New(reader, tasks, ext4.System{})
	apps := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	purposes := purpose.New(reader, tasks, ext4.System{}, files, apps)
	router := httprouter.New()
	storage.RegisterRoutes(router, storage.WithLayoutOperations(reader, files, apps, purposes))
	storage.RegisterEXT4Routes(router, files)
	storage.RegisterLayoutRoutes(router, files, apps, purposes)
	storage.RegisterTaskRoutes(router, tasks)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func() {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{"success": -1001, "error": "M05 isolated harness accepts enrolled image ancestry only"})
		}
		if r.Method != http.MethodGet {
			if r.Method != http.MethodPost || r.Header.Get("X-Quickstart-Storage-Lab") != "3d0a" {
				deny()
				return
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, 512*1024+1))
			if err != nil || len(raw) > 512*1024 {
				deny()
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var input struct {
				Operations []struct {
					ResourceID string `json:"resourceId"`
				} `json:"operations"`
				ResourceID string         `json:"resourceId"`
				Plan       execution.Plan `json:"plan"`
				Key        string         `json:"idempotencyKey"`
			}
			if json.Unmarshal(raw, &input) != nil {
				deny()
				return
			}
			s := reader.Snapshot(r.Context(), true)
			switch r.URL.Path {
			case "/cgi-bin/luci/istore/storage/v1/plans/", "/cgi-bin/luci/istore/storage/v1/lvm/plans/":
				if len(input.Operations) == 0 {
					deny()
					return
				}
				for _, op := range input.Operations {
					if !enrolledAncestry(s, op.ResourceID) {
						deny()
						return
					}
				}
			case "/cgi-bin/luci/istore/storage/v1/purpose/plans/":
				if !enrolledAncestry(s, input.ResourceID) {
					deny()
					return
				}
			case "/cgi-bin/luci/istore/storage/v1/layout/apply/", "/cgi-bin/luci/istore/storage/v1/plans/apply/":
				if _, err = tasks.LookupKey(input.Key); err != nil {
					if len(input.Plan.Request.Targets) == 0 {
						deny()
						return
					}
					for _, target := range input.Plan.Request.Targets {
						if !enrolledAncestry(s, target.ID) {
							deny()
							return
						}
					}
				}
			case "/cgi-bin/luci/istore/storage/v1/submission/cancel/": // Durable cancellation creates no device operation.
			default:
				deny()
				return
			}
		}
		r.Header.Set("X-Forwarded-Sid", "isolated-m05-enrolled-images")
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), true)))
	})
	if err := os.WriteFile("/tmp/quickstart-storage-layout-lab-3d0a.pid", []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
		return err
	}
	server := http.Server{Addr: "127.0.0.1:9195", Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second}
	return server.ListenAndServe()
}
