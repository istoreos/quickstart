package hostapp

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestOwnerAcceptedOperationIsCheckpointedAndFailedOperationIsQueried(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-host-owner-*")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "owner.sock")
	listener, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	posts, queries := 0, 0
	keys := []string{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, e := r.Cookie("linkease_openwrt_sid"); e != nil || c.Value != "owner-valid-session-1234" {
			http.Error(w, "bad session", 401)
			return
		}
		var value any
		switch r.URL.Path {
		case "/apps/lighthost/api/v1/setup":
			value = map[string]any{"state": "review", "dataRoot": map[string]any{"path": "/mnt/data/lighthost", "filesystem": "ext4", "availableBytes": 1073741824}, "checks": []any{map[string]any{"id": "runtime", "blocking": true, "status": "pass"}}}
		case "/apps/lighthost/api/v1/setup/actions":
			mu.Lock()
			posts++
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			mu.Unlock()
			value = map[string]any{"operationId": "owner-operation-1234", "state": "queued"}
		case "/apps/lighthost/api/v1/operations/owner-operation-1234":
			mu.Lock()
			queries++
			mu.Unlock()
			value = map[string]any{"operationId": "owner-operation-1234", "state": "failed"}
		default:
			http.Error(w, "unknown", 404)
			return
		}
		json.NewEncoder(w).Encode(value)
	})}
	go server.Serve(listener)
	defer server.Close()
	n := Native{OwnerSocket: socket}
	st := State{OwnerKey: "persisted-owner-key", Management: appvolume.Binding{Path: "/mnt/data/lighthost"}}
	checkpoints := [][2]string{}
	id, e := n.Verify(context.Background(), st, "owner-valid-session-1234", func(id, status string) error {
		checkpoints = append(checkpoints, [2]string{id, status})
		st.OperationID = id
		st.OwnerStatus = status
		return errors.New("injected after accepted checkpoint")
	})
	if e == nil || id != "owner-operation-1234" {
		t.Fatal(id, e)
	}
	if st.OperationID == "" {
		t.Fatal("accepted operation not saved")
	}
	_, e = n.Verify(context.Background(), st, "owner-valid-session-1234", func(id, status string) error {
		checkpoints = append(checkpoints, [2]string{id, status})
		st.OwnerStatus = status
		return nil
	})
	if e == nil || st.OwnerStatus != "failed" {
		t.Fatal(st, e)
	}
	mu.Lock()
	defer mu.Unlock()
	if posts != 1 || queries != 1 || len(keys) != 1 || keys[0] != "quickstart-persisted-owner-key" {
		t.Fatal(posts, queries, keys)
	}
	if len(checkpoints) != 2 {
		t.Fatal(checkpoints)
	}
}
func TestExplicitResumeRenewsOnlyKnownFailedOwnerAttempt(t *testing.T) {
	for _, ownerState := range []string{"accepted", "running", "failed", "cancelled"} {
		t.Run(ownerState, func(t *testing.T) {
			s, p, m, _ := setup(t)
			p.fail = "verify"
			task := run(t, s, m, Draft{Kind: "management", ResourceID: "fs"}, "owner-attempt-fault")
			st, raw, e := s.store.Load()
			if e != nil {
				t.Fatal(e)
			}
			oldKey := st.OwnerKey
			if oldKey == "" {
				t.Fatal("attempt not persisted before owner call")
			}
			st.OwnerStatus = ownerState
			st.OperationID = "owner-operation-1234"
			if _, e = s.store.Save(st, raw); e != nil {
				t.Fatal(e)
			}
			if task.State == "interrupted" {
				if _, e = m.Reconcile(context.Background(), task.ID, true, true); e != nil {
					t.Fatal(e)
				}
			}
			preview, e := s.Preflight(context.Background(), Draft{Kind: "resume"}, true)
			if e != nil {
				t.Fatal(e)
			}
			var p2 Parameters
			if e = json.Unmarshal(preview.Plan.Request.Parameters, &p2); e != nil {
				t.Fatal(e)
			}
			renew := ownerState == "failed" || ownerState == "cancelled"
			if (p2.OwnerKey != oldKey) != renew {
				t.Fatal("incorrect attempt reuse", ownerState, oldKey, p2.OwnerKey)
			}
		})
	}
}

func TestOwnerReadyShortcutStillChecksExpectedUUID(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-owner-ready-*")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "owner.sock")
	listener, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	r := &reader{s: fixture()}
	binding, e := appvolume.Proof(r.s, "fs", "/mnt/manage/lighthost", "/mnt/manage", "/", true, "lighthost-management")
	if e != nil {
		t.Fatal(e)
	}
	r.s.Resources[2].Identity.UUID = "replacement-uuid"
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"state": "ready", "dataRoot": map[string]any{"path": binding.Path, "filesystem": "ext4", "availableBytes": 1073741824}, "checks": []any{}})
	})}
	go server.Serve(listener)
	defer server.Close()
	n := Native{Reader: r, OwnerSocket: socket}
	if _, e = n.Verify(context.Background(), State{Management: binding}, "owner-valid-session-1234", func(string, string) error { return nil }); e == nil {
		t.Fatal("owner ready bypassed replaced UUID")
	}
}

func TestOwnerMustReportTheRegisteredPoolAndMeasuredCapacity(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-owner-pool-*")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "owner.sock")
	listener, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	pool := "wrong"
	total, used, available := int64(100), int64(20), int64(80)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"runtimeStorage": map[string]any{"pool": pool, "driver": "lvm", "totalBytes": total, "usedBytes": used, "availableBytes": available}})
	})}
	go server.Serve(listener)
	defer server.Close()
	n := Native{OwnerSocket: socket}
	st := State{Pool: &Pool{Name: "expected"}}
	if e = n.ownerStorage(context.Background(), st, "owner-valid-session-1234"); e == nil {
		t.Fatal("wrong owner pool accepted")
	}
	mu.Lock()
	pool = "expected"
	available = 90
	mu.Unlock()
	if e = n.ownerStorage(context.Background(), st, "owner-valid-session-1234"); e == nil {
		t.Fatal("inconsistent capacity accepted")
	}
	mu.Lock()
	available = 80
	mu.Unlock()
	if e = n.ownerStorage(context.Background(), st, "owner-valid-session-1234"); e != nil {
		t.Fatal(e)
	}
}
