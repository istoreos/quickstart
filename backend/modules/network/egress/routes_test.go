package egress

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/julienschmidt/httprouter"
)

func TestEgressRoutesRequireSessionAndKeepPlanReadOnly(t *testing.T) {
	service := &Service{Reader: fixture(t, false), StatePath: t.TempDir() + "/state.json", IncludePath: t.TempDir() + "/egress.nft"}
	router := httprouter.New()
	RegisterRoutes(router, service)
	const base = "/cgi-bin/luci/istore/network/egress/v1/"
	unauthorized := httptest.NewRecorder()
	router.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, base+"status/", nil))
	if !strings.Contains(unauthorized.Body.String(), `"success":-1001`) {
		t.Fatalf("unauthorized catalog: %s", unauthorized.Body.String())
	}
	statusRequest := httptest.NewRequest(http.MethodGet, base+"status/", nil)
	statusRequest.Header.Set("X-Forwarded-Sid", "fixture")
	status := httptest.NewRecorder()
	router.ServeHTTP(status, statusRequest)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"wans"`) {
		t.Fatalf("catalog route failed: %s", status.Body.String())
	}
	if _, err := readState(service.StatePath); err != nil {
		t.Fatal(err)
	}
	planRequest := httptest.NewRequest(http.MethodPost, base+"plan/", strings.NewReader(`{"networkId":"lan","macAddress":"aa:bb:cc:dd:ee:01","wanId":"wan","expectedVersion":"stale"}`))
	planRequest.Header.Set("X-Forwarded-Sid", "fixture")
	preview := httptest.NewRecorder()
	router.ServeHTTP(preview, planRequest)
	if !strings.Contains(preview.Body.String(), "preview again") {
		t.Fatalf("stale plan accepted: %s", preview.Body.String())
	}
}
