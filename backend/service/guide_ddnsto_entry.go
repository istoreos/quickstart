package service

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

// iStore's installed entry providers are the same status-only contract used by
// the store's Open button. Never execute catalogue content or start/stop actions.
var ddnstoEntryName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
var ddnstoEntryDir = "/usr/libexec/istoree"
var ddnstoMetaDir = "/tmp/run/istore-meta/meta"

type ddnstoEntryStatus struct {
	App      string          `json:"app"`
	Web      string          `json:"web"`
	Href     string          `json:"href"`
	Protocol string          `json:"protocol"`
	RPCPort  json.RawMessage `json:"rpcPort"`
	// Intentionally do not deserialize or return auth, token or RPC secrets.
}

// Output is capped even for a malfunctioning provider. WaitDelay also bounds
// inherited pipes left open by a provider's children after cancellation.
type ddnstoEntryOutput struct{ data []byte }

func (b *ddnstoEntryOutput) Write(p []byte) (int, error) {
	if len(b.data)+len(p) > 32768 {
		return 0, io.ErrShortBuffer
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func ddnstoReadEntries(ctx context.Context, apps models.AppInstalledListResponse, host string) map[string]ddnstoEntryStatus {
	result := map[string]ddnstoEntryStatus{}
	if net.ParseIP(host) == nil {
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan string)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range jobs {
				if ctx.Err() != nil {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(ddnstoMetaDir, name+".json"))
				if err != nil || len(raw) > 128*1024 {
					continue
				}
				var meta struct {
					Name  string   `json:"name"`
					Flags []string `json:"flags"`
				}
				if json.Unmarshal(raw, &meta) != nil || meta.Name != name {
					continue
				}
				supported := false
				for _, flag := range meta.Flags {
					if flag == "entrysh" {
						supported = true
					}
				}
				if !supported {
					continue
				}
				path := filepath.Join(ddnstoEntryDir, name+".sh")
				info, err := os.Lstat(path)
				if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
					continue
				}
				callCtx, stop := context.WithTimeout(ctx, time.Second)
				cmd := exec.CommandContext(callCtx, path, "status", host)
				cmd.WaitDelay = 100 * time.Millisecond
				output := &ddnstoEntryOutput{}
				cmd.Stdout = output
				cmd.Stderr = io.Discard
				err = cmd.Run()
				stop()
				if err != nil {
					continue
				}
				var entry ddnstoEntryStatus
				if json.Unmarshal(output.data, &entry) != nil || entry.App != name {
					continue
				}
				mu.Lock()
				result[name] = entry
				mu.Unlock()
			}
		}()
	}
	for _, app := range apps {
		if app == nil || !ddnstoEntryName.MatchString(app.Name) {
			continue
		}
		select {
		case jobs <- app.Name:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	return result
}

// web can be :port/path, a router-local URL, or a path served by uhttpd.
// Reject config pages, external sites, credentials and auth-bearing fragments.
func ddnstoEntryURL(raw, protocol, host string, option func(string) string) string {
	if raw == "" || net.ParseIP(host) == nil {
		return ""
	}
	if protocol == "" {
		protocol = "http"
	}
	if protocol != "http" && protocol != "https" {
		return ""
	}
	if strings.HasPrefix(raw, ":") {
		raw = protocol + "://" + net.JoinHostPort(host, "") + strings.TrimPrefix(raw, ":")
	} else if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		key := "uhttpd.main.listen_http"
		if protocol == "https" {
			key = "uhttpd.main.listen_https"
		}
		base := ""
		for _, listen := range strings.Fields(option(key)) {
			if _, port, err := net.SplitHostPort(listen); err == nil {
				base = protocol + "://" + net.JoinHostPort(host, port)
				break
			}
		}
		if base == "" {
			return ""
		}
		raw = base + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	// Decode before checking so encoded LuCI paths/traversal cannot bypass policy.
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == ".." || segment == "." {
			return ""
		}
	}
	return ddnstoLocalWebURL(raw, host)
}
