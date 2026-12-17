package raid

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/julienschmidt/httprouter"
)

// The browser client and real router share these samples. Service behaviour and
// permission failures remain covered by the existing route/writeflow tests.
func TestSharedRaidContractRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/contracts/storage-raid-baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	var baseline struct {
		Requests []struct {
			Name   string          `json:"name"`
			Method string          `json:"method"`
			Path   string          `json:"path"`
			Body   json.RawMessage `json:"body"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatal(err)
	}
	for _, sample := range baseline.Requests {
		t.Run(sample.Name, func(t *testing.T) {
			backend := &fakeRaidBackend{}
			router := httprouter.New()
			RegisterRoutes(router, backend)
			body := string(sample.Body)
			if body == "null" {
				body = ""
			}
			req := httptest.NewRequest(sample.Method, "/cgi-bin/luci/istore"+sample.Path, strings.NewReader(body))
			req.Header.Set("X-Forwarded-Sid", "contract-session")
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != 200 || len(backend.calls) != 1 || backend.calls[0] != sample.Name {
				t.Fatalf("route contract mismatch: status=%d calls=%v body=%s", response.Code, backend.calls, response.Body)
			}
			var envelope struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || envelope.Error != "" {
				t.Fatalf("unexpected response: %s (%v)", response.Body, err)
			}
		})
	}
}
