package service

import (
	"context"
	"net"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/utils"
)

var readDdnstoRuntime = defaultReadDdnstoRuntime
var ddnstoRuntimeInstalled = CheckAppIsInstalled
var ddnstoRuntimeRunning = CheckAppIsRunning
var ddnstoRuntimeOption = func(ctx context.Context, key string) string {
	value, _, _ := utils.BatchOutErr(ctx, []string{"uci -q get " + utils.ShellQuote(key)}, 3)
	return strings.TrimSpace(value)
}

// Read only explicitly selected options. Do not expose the DDNSTO token or
// infer a local target from the browser's (possibly remote) origin.
func defaultReadDdnstoRuntime(ctx context.Context) (*models.DdnstoRuntime, error) {
	installed, err := ddnstoRuntimeInstalled("ddnsto")
	if err != nil {
		return nil, err
	}
	option := func(key string) string {
		return ddnstoRuntimeOption(ctx, key)
	}
	host := strings.Split(option("network.lan.ipaddr"), "/")[0]
	if net.ParseIP(host) == nil {
		host = ""
	}
	target := ddnstoLANEndpoint(host, option)
	runtime := &models.DdnstoRuntime{Installed: installed, Enabled: option("ddnsto.@ddnsto[0].enabled") == "1", Running: installed && ddnstoRuntimeRunning("ddnsto"), Target: target, Draft: option("quickstart.main.ddnsto_draft"), Targets: []models.DdnstoServiceTarget{}}
	var discoveryErr error
	runtime.Targets, runtime.InstalledPluginIDs, discoveryErr = ddnstoDiscoverServices(ctx, host, option)
	if discoveryErr != nil {
		runtime.DiscoveryError = discoveryErr.Error()
	}

	return runtime, nil
}

func ddnstoLANEndpoint(host string, option func(string) string) string {
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	for _, scheme := range []string{"http", "https"} {
		for _, listener := range strings.Fields(option("uhttpd.main.listen_" + scheme)) {
			addr, port, err := net.SplitHostPort(listener)
			if err != nil {
				continue
			}
			bound := net.ParseIP(addr)
			wildcard := bound.IsUnspecified() && (bound.To4() == nil) == (ip.To4() == nil)
			if addr != "" && !bound.Equal(ip) && !wildcard {
				continue
			}
			n, err := strconv.Atoi(port)
			if err == nil && n >= 1 && n <= 65535 {
				return scheme + "://" + net.JoinHostPort(host, port)
			}
		}
	}
	return ""
}
