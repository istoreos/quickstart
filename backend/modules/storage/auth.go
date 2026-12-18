package storage

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"time"

	"github.com/istoreos/quickstart/backend/modules/homeconfig"
)

type ReadGrant func(context.Context, string) bool

func Authorizer(lookup homeconfig.SessionLookup, grant ReadGrant) homeconfig.Authorize {
	root := homeconfig.RootAuthorizer(lookup)
	return func(r *http.Request) (homeconfig.Access, error) {
		if !IsReadRoute(r) {
			return root(r)
		}
		session, err := homeconfig.VerifySession(r, lookup)
		if err != nil {
			return homeconfig.Access{}, err
		}
		if session.Username == "root" {
			return homeconfig.Access{Read: true, Write: true}, nil
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if grant != nil && grant(ctx, r.Header.Get("X-Forwarded-Sid")) {
			return homeconfig.Access{Read: true}, nil
		}
		return homeconfig.Access{}, errors.New("storage read permission required")
	}
}

// rpcd role configuration must explicitly grant this namespace. No role or
// failed lookup is denial, and this read grant never permits a legacy route.
func LocalReadGrant(ctx context.Context, sid string) bool {
	args, _ := json.Marshal(map[string]string{"ubus_rpc_session": sid, "scope": "ubus", "object": "quickstart.storage", "function": "read"})
	raw, err := exec.CommandContext(ctx, "ubus", "-S", "call", "session", "access", string(args)).Output()
	if err != nil || len(raw) > 4096 {
		return false
	}
	var response struct {
		Access bool `json:"access"`
	}
	return json.Unmarshal(raw, &response) == nil && response.Access
}

// Only these exact storage GET routes share the explicit rpcd read grant.
// Prefix matching would accidentally authorize future mutation endpoints.
func IsReadRoute(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	switch r.URL.Path {
	case "/cgi-bin/luci/istore/storage/v1/sandbox/", "/cgi-bin/luci/istore/storage/v1/sandbox/points/", "/cgi-bin/luci/istore/storage/v1/loops/", "/cgi-bin/luci/istore/storage/v1/backups/", "/cgi-bin/luci/istore/storage/v1/recovery/", "/cgi-bin/luci/istore/storage/v1/attention/", "/cgi-bin/luci/istore/storage/v1/diagnostics/":
		return true
	case "/cgi-bin/luci/istore/storage/v1/raid/selected/", "/cgi-bin/luci/istore/storage/v1/raid/replacement/", "/cgi-bin/luci/istore/storage/v1/maintenance/", "/cgi-bin/luci/istore/storage/v1/lighthost/", "/cgi-bin/luci/istore/storage/v1/docker/", "/cgi-bin/luci/istore/storage/v1/raid/discovery/", "/cgi-bin/luci/istore/storage/v1/inventory/", "/cgi-bin/luci/istore/storage/v1/tasks/", "/cgi-bin/luci/istore/storage/v1/task/", "/cgi-bin/luci/istore/storage/v1/task-by-key/":
		return true
	}
	return false
}
