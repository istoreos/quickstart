package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/homeconfig"
)

func TestStorageReadOnlyDoesNotGrantLegacyOrWrites(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		allowed      bool
	}{
		{"GET", "/cgi-bin/luci/istore/storage/v1/inventory/", true},
		{"POST", "/cgi-bin/luci/istore/storage/v1/inventory/", false},
		{"GET", "/cgi-bin/luci/istore/raid/list/", false},
		{"POST", "/cgi-bin/luci/istore/raid/delete/", false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/inventory/extra", false},
	} {
		called := false
		handler := secureHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(204) }), func(*http.Request) (homeconfig.Access, error) {
			return homeconfig.Access{Read: true, Write: false}, nil
		})
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(httptest.NewRecorder(), r)
		if called != tc.allowed {
			t.Fatalf("%s %s: called=%v", tc.method, tc.path, called)
		}
	}
}
