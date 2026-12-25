package storage

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/homeconfig"
	"net/http/httptest"
	"testing"
)

func TestReadRoleRequiresVerifiedSessionAndExplicitGrant(t *testing.T) {
	lookup := func(context.Context, string) (homeconfig.Session, error) {
		return homeconfig.Session{Username: "viewer", Token: "token"}, nil
	}
	for _, tc := range []struct {
		method, path, token string
		grant, allowed      bool
	}{
		{"GET", "/cgi-bin/luci/istore/storage/v1/loops/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/loops/", "token", false, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/loops/plans/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/loops/apply/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/raid/discovery/", "token", true, true},
		{"POST", "/cgi-bin/luci/istore/storage/v1/raid/prepare/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/raid/discovery/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/inventory/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/attention/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/diagnostics/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/attention/extra", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/attention/channel/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/attention/test/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/attention/alias/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/maintenance/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/raid/selected/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/raid/replacement/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/maintenance/plans/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/maintenance/refresh/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/maintenance/schedules/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/maintenance/apply/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/maintenance/acknowledge/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/raid/selected/apply/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/raid/selected/", "token", false, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/docker/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/sandbox/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/sandbox/points/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/sandbox/points/", "token", false, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/sandbox/points/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/sandbox/points/plans/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/sandbox/points/apply/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/sandbox/", "token", false, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/sandbox/plans/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/sandbox/apply/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/sandbox/maintenance/plans/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/sandbox/maintenance/apply/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/docker/", "token", false, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/docker/plans/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/docker/apply/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/tasks/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/task/", "token", true, true},
		{"GET", "/cgi-bin/luci/istore/storage/v1/task-by-key/", "token", true, true},
		{"POST", "/cgi-bin/luci/istore/storage/v1/task/reconcile/", "token", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/inventory/", "forged", true, false},
		{"GET", "/cgi-bin/luci/istore/storage/v1/inventory/", "token", false, false},
		{"GET", "/cgi-bin/luci/istore/raid/list/", "token", true, false},
		{"POST", "/cgi-bin/luci/istore/storage/v1/plans/", "token", true, false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("X-Forwarded-Sid", "11111111111111111111111111111111")
		r.Header.Set("X-Forwarded-Token", tc.token)
		a, err := Authorizer(lookup, func(context.Context, string) bool { return tc.grant })(r)
		if (err == nil && a.Read) != tc.allowed || a.Write {
			t.Fatalf("%+v: access=%+v err=%v", tc, a, err)
		}
	}
}
