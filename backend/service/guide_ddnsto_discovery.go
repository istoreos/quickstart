package service

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

// Installed metadata supplies identity; registrations supply explicit Web
// capabilities. A LuCI settings entry or a backend API alone is not a Web UI.
var ddnstoDiscoverServices = discoverDdnstoServices
var ddnstoRegistrationDirs = []string{"/usr/share/linkease/apps.d", "/usr/share/linkeasefull/desktop-apps.d"}
var ddnstoConfigPath = regexp.MustCompile(`^/cgi-bin/luci/admin/(?:[a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+/?$`)
var ddnstoUCIKey = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.(?:[a-zA-Z0-9_-]+|@[a-zA-Z0-9_-]+\[[0-9]+\])\.[a-zA-Z0-9_-]+$`)

type ddnstoConfigValue struct {
	Default json.RawMessage `json:"default"`
	Keys    struct {
		UCI string `json:"uci"`
	} `json:"keys"`
}

func (v ddnstoConfigValue) value(option func(string) string) string {
	if ddnstoUCIKey.MatchString(v.Keys.UCI) {
		if value := option(v.Keys.UCI); value != "" {
			return value
		}
	}
	var value string
	if json.Unmarshal(v.Default, &value) == nil {
		return value
	}
	return string(v.Default)
}

type ddnstoAppRegistration struct {
	SchemaVersion int    `json:"schemaVersion"`
	ID            string `json:"id"`
	Desktop       struct {
		Mode   string `json:"mode"`
		Target struct {
			Scheme   string            `json:"scheme"`
			HostMode string            `json:"hostMode"`
			Port     ddnstoConfigValue `json:"port"`
			Path     string            `json:"path"`
		} `json:"target"`
		Access struct {
			Scope string `json:"scope"`
		} `json:"access"`
	} `json:"desktop"`
	Standalone struct {
		ExternalOpen struct {
			Enabled     bool   `json:"enabled"`
			Scheme      string `json:"scheme"`
			DefaultPort int    `json:"defaultPort"`
			Path        string `json:"path"`
		} `json:"externalOpen"`
	} `json:"standalone"`
	Backend struct {
		Scheme           string `json:"scheme"`
		PortFromUCI      string `json:"portFromUci"`
		DefaultPort      int    `json:"defaultPort"`
		ExternalBasePath string `json:"externalBasePath"`
		Values           struct {
			Port                ddnstoConfigValue  `json:"port"`
			ExternalPortEnabled *ddnstoConfigValue `json:"externalPortEnabled"`
		} `json:"values"`
	} `json:"backend"`
}

func (m ddnstoAppRegistration) configKeys() []string {
	return []string{m.Desktop.Target.Port.Keys.UCI, m.Backend.PortFromUCI, m.Backend.Values.Port.Keys.UCI}
}
func (m ddnstoAppRegistration) matches(app *models.AppInstalled) bool {
	if m.ID == app.Name {
		return true
	}
	// Some registrations use a display ID different from the package name.
	// Bind them through their declared config namespace, not a name alias table.
	for _, key := range m.configKeys() {
		if !ddnstoUCIKey.MatchString(key) {
			continue
		}
		namespace := strings.SplitN(key, ".", 2)[0]
		if namespace == app.Name {
			return true
		}
		for _, dependency := range app.Depends {
			if namespace == dependency {
				return true
			}
		}
	}
	return false
}

func (m ddnstoAppRegistration) endpoint(host string, option func(string) string) string {
	if m.SchemaVersion != 1 || m.Desktop.Mode == "builtin" || net.ParseIP(host) == nil {
		return ""
	}
	external := m.Standalone.ExternalOpen
	target := m.Desktop.Target
	scheme, path, port := "", "", ""
	if m.Desktop.Mode == "iframe" && target.HostMode == "request-host" {
		scheme, path, port = target.Scheme, target.Path, target.Port.value(option)
	} else if external.Enabled {
		scheme, path = external.Scheme, external.Path
		if scheme == "" {
			scheme = m.Backend.Scheme
		}
		if path == "" {
			path = m.Backend.ExternalBasePath
		}
		if gate := m.Backend.Values.ExternalPortEnabled; gate != nil {
			enabled := gate.value(option)
			if enabled != "true" && enabled != "1" {
				return ""
			}
		}
		if ddnstoUCIKey.MatchString(m.Backend.PortFromUCI) {
			port = option(m.Backend.PortFromUCI)
		}
		if port == "" {
			port = m.Backend.Values.Port.value(option)
		}
		if port == "" && external.DefaultPort > 0 {
			port = strconv.Itoa(external.DefaultPort)
		}
		if port == "" && m.Backend.DefaultPort > 0 {
			port = strconv.Itoa(m.Backend.DefaultPort)
		}
	} else {
		return ""
	}
	if external.Enabled && external.Path != "" {
		path = external.Path
	}
	if path == "" {
		path = "/"
	}
	if scheme != "http" && scheme != "https" {
		return ""
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return ""
	}
	return ddnstoLocalWebURL(scheme+"://"+net.JoinHostPort(host, strconv.Itoa(n))+path, host)
}

func ddnstoLocalWebURL(raw, host string) string {
	u, err := url.Parse(raw)
	if err != nil || net.ParseIP(host) == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.Equal(net.ParseIP(host)) {
		return ""
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return ""
		}
	}
	if strings.HasPrefix(u.Path, "//") || strings.HasPrefix(u.Path, "/cgi-bin/") || strings.ContainsAny(u.Path, "\r\n\x00\\") {
		return ""
	}
	return u.String()
}

func discoverDdnstoServices(ctx context.Context, host string, option func(string) string) ([]models.DdnstoServiceTarget, []string, error) {
	targets := []models.DdnstoServiceTarget{}
	if _, err := os.Stat("/tmp/run/istore-meta/meta"); err != nil {
		return targets, nil, fmt.Errorf("已安装插件列表暂不可用")
	}
	apps, err := AppInstalledListValue(ctx)
	if err != nil {
		return targets, nil, fmt.Errorf("已安装插件列表读取失败")
	}
	registrations := []ddnstoAppRegistration{}
	seen := map[string]bool{}
	for _, directory := range ddnstoRegistrationDirs {
		files, _ := filepath.Glob(filepath.Join(directory, "*.json"))
		for _, file := range files {
			info, err := os.Stat(file)
			if err != nil || !info.Mode().IsRegular() || info.Size() > 128*1024 {
				continue
			}
			raw, err := os.ReadFile(file)
			var m ddnstoAppRegistration
			if err != nil || json.Unmarshal(raw, &m) != nil || m.ID == "" || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			registrations = append(registrations, m)
		}
	}
	entries := ddnstoReadEntries(ctx, apps, host)
	installedIDs := []string{}
	seenApps := map[string]bool{}
	for _, app := range apps {
		if app == nil || app.Name == "" || seenApps[app.Name] {
			continue
		}
		seenApps[app.Name] = true
		installedIDs = append(installedIDs, app.Name)
		address, warning := "", ""
		entryMetadata := entries[app.Name]
		separateRPC := len(entryMetadata.RPCPort) > 0 && string(entryMetadata.RPCPort) != "0" && string(entryMetadata.RPCPort) != "null"
		for _, m := range registrations {
			if !m.matches(app) {
				continue
			}
			if candidate := m.endpoint(host, option); candidate != "" {
				address = candidate
				if m.Desktop.Access.Scope == "lan" {
					warning = "插件声明仅限局域网，远程访问时部分功能可能不可用。"
				}
				break
			}
		}
		// A catalogue may explicitly publish a local HTTP(S) service URL instead
		// of a settings page. Never follow metadata to a public or arbitrary host.
		if address == "" {
			address = ddnstoEntryURL(app.Entry, "", host, option)
		}
		if address == "" {
			if entry, ok := entries[app.Name]; ok {
				address = ddnstoEntryURL(entry.Web, entry.Protocol, host, option)
				if address == "" {
					address = ddnstoEntryURL(entry.Href, entry.Protocol, host, option)
				}
				if address != "" && len(entry.RPCPort) > 0 && string(entry.RPCPort) != "0" && string(entry.RPCPort) != "null" {
					warning = "此入口仅包含网页界面，另有独立 RPC 服务。需额外配置 RPC 的远程地址与认证，不能仅靠此域名管理服务。"
				}
			}
		}
		if address == "" {
			continue
		}
		name := app.Title
		if name == "" {
			name = app.Name
		}
		configURL := ""
		if ddnstoConfigPath.MatchString(app.Entry) {
			configURL = app.Entry
		}
		targets = append(targets, models.DdnstoServiceTarget{ID: app.Name, Name: name, LocalAddress: address, Warning: warning, ConfigURL: configURL, SeparateRPC: separateRPC})
	}
	// Verify HTTP response instead of guessing the process name (e.g. FastNet).
	// This client only receives validated router-LAN endpoints; no redirects,
	// credentials, proxy environment, response body, or service-start actions.
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: time.Second}).DialContext, DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}} // Local plugins commonly use self-signed certificates.
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range targets {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-probeCtx.Done():
				return
			}
			req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, targets[i].LocalAddress, nil)
			if err != nil {
				return
			}
			response, err := client.Do(req)
			if err != nil {
				return
			}
			response.Body.Close()
			targets[i].Running = response.StatusCode >= 200 && response.StatusCode < 500 && response.StatusCode != 404
		}(i)
	}
	wg.Wait()
	return targets, installedIDs, nil
}
