// Task-scoped VM observer and receiver. Device fault injection is restricted to
// the two enrolled M08 array members and their exact persisted array UUID.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
	"github.com/julienschmidt/httprouter"
)

const toolsDir = "/etc/quickstart/storage/m09-3d0a-tools"
const arrayUUID = "fc001faf-a704-d753-314b-657d4378f9da"

func ownArray(ctx context.Context, reader *inventory.Collector) (inventory.Resource, []inventory.Resource, error) {
	snapshot := reader.Snapshot(ctx, true)
	var array inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && r.Identity.UUID == arrayUUID {
			array = r
		}
	}
	if array.ID == "" || array.CurrentPath != "/dev/md101" || !array.Identity.Reliable || len(array.Mounts) > 0 {
		return array, nil, errors.New("fixture MD missing/changed/mounted")
	}
	var roots []inventory.Resource
	// Find both exact fixture images even when one has been removed from MD.
	for _, r := range snapshot.Resources {
		if r.Kind != "disk" {
			continue
		}
		identity, e := labsource.Verify(filepath.Base(r.CurrentPath))
		if e != nil || identity != r.Identity.Key {
			continue
		}
		raw, e := os.ReadFile(filepath.Join("/sys/class/block", filepath.Base(r.CurrentPath), "loop/backing_file"))
		if e != nil {
			continue
		}
		image := strings.TrimSpace(string(raw))
		if image == "/etc/quickstart/storage/test-disks/m08-3d0a-one.img" || image == "/etc/quickstart/storage/test-disks/m08-3d0a-two.img" {
			if r.Protected || len(r.Mounts) > 0 {
				return array, nil, errors.New("fixture protected")
			}
			roots = append(roots, r)
		}
	}
	if len(roots) != 2 {
		return array, nil, errors.New("fixture exact enrolled members not found")
	}
	return array, roots, nil
}
func fault(ctx context.Context, reader *inventory.Collector, manager *execution.Manager, mode string) (any, error) {
	var result any
	e := manager.WithHostLease(ctx, func(ctx context.Context) error {
		array, roots, e := ownArray(ctx, reader)
		if e != nil {
			return e
		}
		target := roots[1]
		marker := filepath.Join(toolsDir, "fault.json")
		if mode == "recover" {
			var saved struct {
				ID       string `json:"id"`
				Identity string `json:"identity"`
			}
			raw, e := os.ReadFile(marker)
			if e != nil {
				return e
			}
			if json.Unmarshal(raw, &saved) != nil {
				return errors.New("fixture fault record invalid")
			}
			found := false
			for _, r := range roots {
				if r.ID == saved.ID && r.Identity.Key == saved.Identity {
					target = r
					found = true
				}
			}
			if !found {
				return errors.New("fixture fault target changed")
			}
		}
		// Keep both source handles open during the explicit test-only native fault.
		var handles []*os.File
		defer func() {
			for _, f := range handles {
				f.Close()
			}
		}()
		for _, r := range roots {
			f, e := os.Open(r.CurrentPath)
			if e != nil {
				return e
			}
			handles = append(handles, f)
		}
		if mode == "fail" {
			if array.Details["mdDegraded"] != "0" || array.Details["mdSyncAction"] != "idle" {
				return errors.New("fixture not healthy/idle")
			}
			raw, _ := json.Marshal(map[string]string{"id": target.ID, "identity": target.Identity.Key})
			if e = os.WriteFile(marker, raw, 0600); e != nil {
				return e
			}
		}
		operation := "--fail"
		if mode == "recover" {
			operation = "--add" // Same native existing-member path used by legacy Recover.
		}
		raw, e := exec.CommandContext(ctx, "mdadm", array.CurrentPath, operation, target.CurrentPath).CombinedOutput()
		result = map[string]any{"array": array.ID, "member": target.ID, "operation": operation, "output": string(raw)}
		if e == nil && mode == "fail" {
			raw, e = exec.CommandContext(ctx, "mdadm", array.CurrentPath, "--remove", target.CurrentPath).CombinedOutput()
			result.(map[string]any)["removeOutput"] = string(raw)
		}
		return e
	})
	return result, e
}

type receiver struct{ mu sync.Mutex }

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.URL.Path != "/m09-3d0a/events" || req.Method != "POST" {
		http.NotFound(w, req)
		return
	}
	defer req.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(req.Body, 4097))
	if e != nil || len(raw) > 4096 {
		http.Error(w, "size", 400)
		return
	}
	var payload attention.Payload
	if json.Unmarshal(raw, &payload) != nil || payload.DeliveryID == "" || req.Header.Get("Idempotency-Key") != payload.DeliveryID {
		http.Error(w, "payload", 400)
		return
	}
	status := 204
	if _, e := os.Stat(filepath.Join(toolsDir, "reject")); e == nil {
		status = 503
	}
	entry, _ := json.Marshal(map[string]any{"at": time.Now().UTC(), "payload": payload, "status": status, "idempotencyKey": req.Header.Get("Idempotency-Key")})
	f, e := os.OpenFile(filepath.Join(toolsDir, "receiver.jsonl"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if e != nil {
		http.Error(w, "record", 500)
		return
	}
	_, e = f.Write(append(entry, '\n'))
	if e == nil {
		e = f.Sync()
	}
	f.Close()
	if e != nil {
		http.Error(w, "record", 500)
		return
	}
	w.WriteHeader(status)
}
func serve(ctx context.Context, reader *inventory.Collector, manager *execution.Manager) error {
	s := attention.New(attention.NativeSource{Reader: reader, Tasks: manager}, manager, nil, attention.StatePath)
	router := httprouter.New()
	storage.RegisterRoutes(router, reader)
	storage.RegisterAttentionRoutes(router, s, manager)
	// Read the actual M08 ledger without starting its scheduler or exposing writes.
	httpapi.GetJSON(router, "/cgi-bin/luci/istore/storage/v1/maintenance/", func(context.Context, *http.Request) (any, error) {
		v, e := maintenance.New(reader, manager, maintenance.Native{Reader: reader}, maintenance.StatePath).State()
		return map[string]any{"success": 0, "result": v}, e
	})
	server := http.Server{Addr: "127.0.0.1:9199", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Header.Get("X-Quickstart-Storage-Lab") != "3d0a" {
			http.Error(w, "fixture header required", 403)
			return
		}
		r.Header.Set("X-Forwarded-Sid", "m09-loopback-fixture-only")
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), r.Header.Get("X-Storage-Lab-Read-Only") != "1")))
	})}
	receiverServer := http.Server{Addr: "192.168.30.7:9219", Handler: &receiver{}, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); server.Close(); receiverServer.Close() }()
	go s.Run(ctx)
	go receiverServer.ListenAndServe()
	return server.ListenAndServe()
}
func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "root and explicit mode required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Hour)
	defer cancel()
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	var result any
	var e error
	switch os.Args[1] {
	case "coverage-probe":
		source := attention.NativeSource{Reader: reader, Tasks: tasks}
		before, err := source.Observe(ctx)
		if err != nil {
			e = err
			break
		}
		bad := filepath.Join(toolsDir, "unreadable-owner.json")
		if err = os.WriteFile(bad, []byte("{"), 0600); err != nil {
			e = err
			break
		}
		source.HostStatePath = bad
		after, err := source.Observe(ctx)
		if err != nil {
			e = err
			break
		}
		count := 0
		for _, v := range before.Signals {
			if v.Kind != "mount-failed" || !v.Known || v.Active {
				continue
			}
			for _, next := range after.Signals {
				if next.Binding == v.Binding && next.Kind == v.Kind && !next.Active {
					if next.Known {
						e = errors.New("healthy owner cleared unknown shared registration")
					}
					count++
				}
			}
		}
		if !after.Partial || count == 0 {
			e = errors.New("coverage probe did not exercise healthy owner and invalid registration")
		}
		result = map[string]any{"status": "passed", "beforeSignals": before.Signals, "afterSignals": after.Signals, "partial": after.Partial, "healthyChecksHeldUnknown": count, "scope": "actual Docker owner check with isolated unreadable LightHost registration path; real owner records untouched"}
	case "serve":
		e = serve(ctx, reader, tasks)
	case "fail", "recover":
		result, e = fault(ctx, reader, tasks, os.Args[1])
	default:
		e = errors.New("unknown mode")
	}
	if result != nil {
		json.NewEncoder(os.Stdout).Encode(result)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
