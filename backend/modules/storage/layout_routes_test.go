package storage

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"github.com/julienschmidt/httprouter"
)

func TestLayoutRoutesRejectUnprivilegedUnknownActionsAndInputBeforeCreatingTasks(t *testing.T) {
	r := legacyFixture()
	tasks := execution.New(r, t.TempDir())
	files := ext4.New(r, tasks, ext4.System{})
	apps := lvm.New(r, tasks, lvm.Native{Reader: r}, ownership.Store{Path: filepath.Join(t.TempDir(), "owners.json")})
	purposes := purpose.New(r, tasks, ext4.System{}, files, apps)
	router := httprouter.New()
	RegisterLayoutRoutes(router, files, apps, purposes)
	for _, test := range []struct {
		path, body, want string
		allowed          bool
	}{
		{"lvm/plans/", `{"operations":[{"kind":"create-system-pool","resourceId":"disk"}]}`, "PERMISSION_DENIED", false},
		{"purpose/plans/", `{"kind":"prepare-purpose-layout","resourceId":"disk","uses":[{"purpose":"files","remaining":true}]}`, "PERMISSION_DENIED", false},
		{"purpose/plans/", `{"kind":"prepare-purpose-layout","shell":"mkfs"}`, "unknown field", true},
		{"lvm/plans/", `{"operations":[]} {"operations":[]}`, "仅接受一份JSON", true},
		{"layout/apply/", `{"plan":{"request":{"action":"raid/create"}}}`, "LAYOUT_PLAN_TYPE_INVALID", true},
		{"purpose/plans/", `{"kind":"` + strings.Repeat("x", 512*1024) + `"}`, "request body too large", true},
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
	list, err := tasks.List()
	if err != nil || len(list) != 0 {
		t.Fatal("rejected layout wrote journal", list, err)
	}
}
