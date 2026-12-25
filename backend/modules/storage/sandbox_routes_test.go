package storage

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/julienschmidt/httprouter"
)

func TestSandboxWireRejectsUnauthorizedOrAmbiguousRequestsBeforeIntent(t *testing.T) {
	dir := t.TempDir()
	reader := legacyFixture()
	manager := execution.New(reader, filepath.Join(dir, "tasks"))
	owner := sandboxapp.Service{Reader: reader, Tasks: manager, Ownership: ownership.Store{Path: filepath.Join(dir, "volumes.json")}, Roots: ownership.SandboxStore{Path: filepath.Join(dir, "root", "root.json")}}
	router := httprouter.New()
	RegisterSandboxRoutes(router, owner)
	for _, c := range []struct {
		path, body, want string
		allowed          bool
	}{
		{"sandbox/plans/", `{"kind":"enable","resourceId":"lv:one"}`, "PERMISSION_DENIED", false},
		{"sandbox/maintenance/plans/", `{"action":"exit","resourceId":"lv:one"}`, "PERMISSION_DENIED", false},
		{"sandbox/maintenance/plans/", `{"action":"exit","resourceId":"lv:one","command":"reboot"}`, "unknown field", true},
		{"sandbox/maintenance/plans/", `{"action":"exit"} {"action":"reenter"}`, "仅接受一份JSON", true},
		{"sandbox/maintenance/apply/", `{"plan":{},"idempotencyKey":"maintenance-wire-key","confirmation":"退出沙箱并重启","acknowledged":true}`, "PERMISSION_DENIED", false},
		{"sandbox/maintenance/apply/", `{"plan":{"request":{"action":"recovery-restore"}},"idempotencyKey":"maintenance-wire-key","acknowledged":true}`, "SANDBOX_MAINTENANCE_PLAN_INVALID", true},
		{"sandbox/maintenance/apply/", `{"plan":{},"command":"mkfs"}`, "unknown field", true},
		{"sandbox/plans/", `{"kind":"enable","resourceId":"lv:one","mountPoint":"/overlay"}`, "unknown field", true},
		{"sandbox/plans/", `{"kind":"enable"} {"kind":"resume"}`, "仅接受一份JSON", true},
		{"sandbox/plans/", `{"kind":"enable","resourceId":"` + strings.Repeat("a", 512*1024) + `"}`, "request body too large", true},
		{"sandbox/apply/", `{"plan":{},"idempotencyKey":"root-wire-key-123","confirmation":"开启并重启","acknowledged":true}`, "PERMISSION_DENIED", false},
		{"sandbox/apply/", `{"plan":{},"idempotencyKey":"root-wire-key-123","confirmation":"开启并重启","acknowledged":false}`, "CONFIRMATION_REQUIRED", true},
		{"sandbox/apply/", `{"plan":{"request":{"action":"system-lvm"}},"idempotencyKey":"root-wire-key-123","confirmation":"开启并重启","acknowledged":true}`, "SANDBOX_PLAN_INVALID", true},
		{"sandbox/apply/", `{"plan":{},"idempotencyKey":"root-wire-key-123","acknowledged":true,"command":"mkfs"}`, "unknown field", true},
	} {
		req := httptest.NewRequest(http.MethodPost, "/cgi-bin/luci/istore/storage/v1/"+c.path, strings.NewReader(c.body))
		req.Header.Set("X-Forwarded-Sid", "test-only-session")
		req = req.WithContext(inventory.WithWriteAccess(req.Context(), c.allowed))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if !strings.Contains(w.Body.String(), c.want) {
			t.Fatal(c.path, w.Code, w.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "root")); !os.IsNotExist(err) {
		t.Fatal("rejected wire request saved root intent", err)
	}
	tasks, err := manager.List()
	if err != nil || len(tasks) != 0 {
		t.Fatal("rejected wire request accepted a task", err)
	}
}
