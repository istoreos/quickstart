package service

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"testing"
)

func TestDdnstoRuntimeUsesLANAndReadsOnlyWhitelistedState(t *testing.T) {
	previousDiscovery := ddnstoDiscoverServices
	previousOption, previousInstalled, previousRunning := ddnstoRuntimeOption, ddnstoRuntimeInstalled, ddnstoRuntimeRunning
	defer func() {
		ddnstoDiscoverServices = previousDiscovery
		ddnstoRuntimeOption, ddnstoRuntimeInstalled, ddnstoRuntimeRunning = previousOption, previousInstalled, previousRunning
	}()
	options := map[string]string{"network.lan.ipaddr": "192.168.100.1/24", "uhttpd.main.listen_http": "0.0.0.0:8080 [::]:8080", "ddnsto.@ddnsto[0].enabled": "0", "quickstart.main.ddnsto_draft": "null", "aria2.main.rpc_listen_port": "6800", "aria2.main.rpc_secure": "0"}
	ddnstoRuntimeOption = func(_ context.Context, key string) string {
		value, ok := options[key]
		if !ok {
			t.Fatalf("unexpected option read: %s", key)
		}
		return value
	}
	ddnstoRuntimeInstalled = func(name string) (bool, error) { return name == "ddnsto" || name == "aria2", nil }
	ddnstoRuntimeRunning = func(name string) bool { return name == "aria2" }
	ddnstoDiscoverServices = func(_ context.Context, host string, _ func(string) string) ([]models.DdnstoServiceTarget, []string, error) {
		address := ""
		if host != "" {
			address = "http://" + host + ":6800"
		}
		return []models.DdnstoServiceTarget{{ID: "service-from-registration", LocalAddress: address}}, []string{"service-from-registration"}, nil
	}
	runtime, err := defaultReadDdnstoRuntime(context.Background())
	if err != nil || runtime.Target != "http://192.168.100.1:8080" || runtime.Enabled || runtime.Running || !runtime.Installed {
		t.Fatalf("unexpected runtime: %#v %v", runtime, err)
	}
	if len(runtime.Targets) != 1 || runtime.Targets[0].LocalAddress != "http://192.168.100.1:6800" {
		t.Fatalf("unexpected discovery: %#v", runtime.Targets)
	}
	options["network.lan.ipaddr"] = "invalid-host"
	runtime, _ = defaultReadDdnstoRuntime(context.Background())
	if runtime.Target != "" || runtime.Targets[0].LocalAddress != "" {
		t.Fatal("invalid LAN address must not create guessed targets")
	}
}

func TestDdnstoLANEndpointSelectsReachableListener(t *testing.T) {
	options := map[string]string{"uhttpd.main.listen_http": "127.0.0.1:80", "uhttpd.main.listen_https": "[::]:443 192.168.1.1:8443"}
	opt := func(k string) string { return options[k] }
	if target := ddnstoLANEndpoint("192.168.1.1", opt); target != "https://192.168.1.1:8443" {
		t.Fatal(target)
	}
	if target := ddnstoLANEndpoint("fd00::1", opt); target != "https://[fd00::1]:443" {
		t.Fatal(target)
	}
	delete(options, "uhttpd.main.listen_https")
	if target := ddnstoLANEndpoint("192.168.1.1", opt); target != "" {
		t.Fatal(target)
	}
}
