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
	result["settings"] = map[string]any{
		"finish":      &models.SDKNormalResponse{},
		"staticWrite": &models.JSONResponse{},
		"need":        &models.GuideNeedSetupResponse{Result: &models.GuideNeedSetupInfo{Need: true, Wifi: true}},
		"needFalse":   &models.GuideNeedSetupResponse{Result: &models.GuideNeedSetupInfo{}},
		"lan":         &models.GuideLanSettingResponse{Result: &models.GuideLanSettingResponseResult{LanIP: "192.168.8.1", NetMask: "255.255.255.0", EnableDhcp: true, DhcpStart: "192.168.8.100", DhcpEnd: "192.168.8.249"}},
		"client":      &models.GuideClientModeResponse{Result: &models.GuideClientModeResponseResult{WanProto: "dhcp", StaticIP: "10.0.0.2", SubnetMask: "255.255.255.0", Gateway: "10.0.0.1", DNSProto: "auto"}},
		"dnsAuto":     &models.GuideDNSConfigResponse{Result: &models.GuideDNSConfigResponseResult{InterfaceName: "wan", DNSProto: "auto"}},
		"dnsManual":   &models.GuideDNSConfigResponse{Result: &models.GuideDNSConfigResponseResult{InterfaceName: "wan", DNSProto: "manual", ManualDNSIP: []string{"1.1.1.1"}}},
		"pppoe":       &models.GuidePppoeStatusResponse{Result: &models.GuidePppoeStatusResponseResult{Account: "fixture-account", Password: "fixture-password"}},
	}
	result["systemOperations"] = map[string]any{
        "token": &models.SystemCsrfTokenResponse{Result: &models.SystemCsrfTokenResponseResult{Token: "fixture-token"}},
        "modulesEmpty": &models.SystemModuleSettingsResponse{Result: &models.SystemModuleSettingsResponseResult{DiableDisplay: []string{}}},
        "modules": &models.SystemModuleSettingsResponse{Result: &models.SystemModuleSettingsResponseResult{DiableDisplay: []string{"devices", "unknown ' $ ` module"}}},
        "passwordUnchanged": &models.SDKNormalResponse{Error: models.ResponseError("-100"), Scope: models.ResponseScope("system.setpassd")},
    }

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
