package storage

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
)

func TestEXT4RoutesRejectUnprivilegedMalformedAndOversizedPlans(t *testing.T) {
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	planner := ext4.New(reader, manager, ext4.System{})
	router := httprouter.New()
	RegisterEXT4Routes(router, planner)
	RegisterTaskRoutes(router, manager)
	for _, test := range []struct {
		path, body, want string
		allowed          bool
	}{
		{"plans/", `{"operations":[{"kind":"prepare-ext4-disk","resourceId":"/dev/sdb","mountPoint":"/mnt/new"}]}`, "PERMISSION_DENIED", false},
		{"plans/", `{"operations":[],"shell":"mkfs"}`, "unknown field", true},
		{"plans/", `{"operations":[]} {"operations":[]}`, "仅接受一份JSON", true},
		{"plans/", `{"operations":[{"kind":"` + strings.Repeat("x", 512*1024) + `"}]}`, "request body too large", true},
		{"submission/cancel/", `{"key":"cancel-route-123"}`, "PERMISSION_DENIED", false},
	} {
		req := httptest.NewRequest(http.MethodPost, "/cgi-bin/luci/istore/storage/v1/"+test.path, strings.NewReader(test.body))
		req.Header.Set("X-Forwarded-Sid", "test-only-session")
		req = req.WithContext(inventory.WithWriteAccess(req.Context(), test.allowed))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if !strings.Contains(w.Body.String(), test.want) {
			t.Fatal(test.path, w.Body.String())
		}
	}
	records, err := manager.List()
	if err != nil || len(records) != 0 {
		t.Fatal("rejected request created task", records, err)
	}
}
