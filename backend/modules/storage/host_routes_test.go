package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHostMutationRoutesDenyReadOnlyBeforeProviderOrTaskAccess(t *testing.T) {
	router := httprouter.New()
	RegisterHostRoutes(router, hostapp.New(nil, nil, nil, hostapp.Store{}))
	for path, body := range map[string]string{"plans/": `{"kind":"migrate","resourceId":"any"}`, "apply/": `{"plan":{},"idempotencyKey":"eight-chars","confirmation":"any","acknowledged":true}`} {
		r := httptest.NewRequest("POST", "/cgi-bin/luci/istore/storage/v1/lighthost/"+path, strings.NewReader(body))
		r.Header.Set("X-Forwarded-Sid", "read-only-unit-session")
		r = r.WithContext(inventory.WithWriteAccess(r.Context(), false))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if !bytes.Contains(w.Body.Bytes(), []byte("PERMISSION_DENIED")) {
			t.Fatal(path, w.Body.String())
		}
	}
}

func TestHostLocationRouteIsReadOnlyAndSeparatesWritePermission(t *testing.T) {
	reader := &locationReader{}
	router := httprouter.New()
	RegisterHostRoutes(router, hostapp.New(reader, nil, nil, hostapp.Store{}))
	for _, allowed := range []bool{false, true} {
		r := httptest.NewRequest("GET", "/cgi-bin/luci/istore/storage/v1/lighthost/locations/", nil)
		r.Header.Set("X-Forwarded-Sid", "location-read-unit-session")
		r = r.WithContext(inventory.WithWriteAccess(r.Context(), allowed))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var response struct {
			Success int               `json:"success"`
			Result  hostapp.Locations `json:"result"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Success != 0 || response.Result.CanManage != allowed || response.Result.Items == nil {
			t.Fatal(w.Body.String(), err)
		}
	}
	if reader.calls != 2 {
		t.Fatal(reader.calls)
	}
}

type locationReader struct{ calls int }

func (r *locationReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.calls++
	return inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{}}
}
