// Package contract records actual Go wire responses for cross-language tests.
package contract

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/guidestorage/downloadservices"
	"github.com/istoreos/quickstart/backend/modules/homeconfig"
)

func TestGoWireContracts(t *testing.T) {
	missing := downloadservices.BuildStatusResponse(
		&downloadservices.Aria2Snapshot{Status: "not installed", WebPath: "/ariang"},
		&downloadservices.QbittorrentSnapshot{Status: "not installed"},
		&downloadservices.TransmissionSnapshot{Status: "not installed"},
	)
	normal := models.ResponseSuccess(0)
	recorder := httptest.NewRecorder()
	httpapi.RespondJSON(200, &models.SDKNormalResponse{Success: &normal}, recorder)
	var success any
	if err := json.Unmarshal(recorder.Body.Bytes(), &success); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 200 {
		t.Fatal(recorder.Code)
	}
	authorizer := func(*http.Request) (homeconfig.Access, error) { return homeconfig.Access{Read: true, Write: true}, nil }
	repository := homeconfig.NewStore(t.TempDir())
	handler := homeconfig.Handler(repository, "launcher", authorizer)
	request := httptest.NewRequest(http.MethodGet, "/cgi-bin/luci/istore/home/v1/launcher/", nil)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var home any
	if err := json.Unmarshal(recorder.Body.Bytes(), &home); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{"downloadMissing": missing, "sdkSuccess": success, "homeMissingRepository": home}
	raw, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("QSR_WIRE_FIXTURES"); path != "" {
		if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
