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
	"github.com/julienschmidt/httprouter"
)

func ownedResource(snapshot inventory.Snapshot, id string) bool {
	seen := map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if seen[id] {
			return false
		}
		seen[id] = true
		r, ok := snapshot.Resource(id)
		if !ok || !r.Identity.Reliable {
			return false
		}
		if r.Kind == "disk" && r.Details["blockType"] == "loop" && strings.HasPrefix(r.Identity.Key, "test-image:") {
			return true
		}
		if len(r.Parents) != 1 {
			return false
		}
		return visit(r.Parents[0])
	}
	return visit(id)
}

// The harness binds loopback only and denies every write outside enrolled test
// image ancestry. Production authorization is tested separately in server tests.
func serve() {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/ext4-lab-tasks-3d0a")
	planner := ext4.New(reader, tasks, ext4.System{})
	router := httprouter.New()
	storage.RegisterRoutes(router, storage.WithOrdinaryOperations(reader, planner))
	storage.RegisterEXT4Routes(router, planner)
	storage.RegisterTaskRoutes(router, tasks)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		deny := func() {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": -1001, "error": "test harness accepts only its enrolled loop resources"})
		}
		if r.Method != http.MethodGet {
			if r.Method != http.MethodPost || r.Header.Get("X-Quickstart-Storage-Lab") != "3d0a" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				deny()
				return
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024+1))
			if err != nil || len(raw) > 1024*1024 {
				deny()
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var input struct {
				Operations []ext4.Draft   `json:"operations"`
				Plan       execution.Plan `json:"plan"`
				Key        string         `json:"idempotencyKey"`
			}
			if json.Unmarshal(raw, &input) != nil {
				deny()
				return
			}
			snapshot := reader.Snapshot(r.Context(), true)
			switch r.URL.Path {
			case "/cgi-bin/luci/istore/storage/v1/plans/":
				if len(input.Operations) == 0 {
					deny()
					return
				}
				for _, op := range input.Operations {
					if !ownedResource(snapshot, op.ResourceID) {
						deny()
						return
					}
				}
			case "/cgi-bin/luci/istore/storage/v1/plans/apply/":
				_, existing := tasks.LookupKey(input.Key)
				if existing != nil {
					if len(input.Plan.Request.Targets) == 0 {
						deny()
						return
					}
					for _, target := range input.Plan.Request.Targets {
						if !ownedResource(snapshot, target.ID) {
							deny()
							return
						}
					}
				}
			default:
				deny()
				return
			}
		}
		r.Header.Set("X-Forwarded-Sid", "isolated-loop-test-harness")
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), true)))
	})
	must(os.WriteFile("/tmp/quickstart-storage-ext4-lab-3d0a.pid", []byte(fmt.Sprint(os.Getpid())), 0600))
	fmt.Println("loop-only storage harness listening on 127.0.0.1:9194")
	server := http.Server{Addr: "127.0.0.1:9194", Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	must(server.ListenAndServe())
}
