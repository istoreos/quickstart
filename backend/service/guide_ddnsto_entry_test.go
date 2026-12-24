package service

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/models"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDdnstoEntryURLs(t *testing.T) {
	option := func(key string) string { return "0.0.0.0:8080" }
	for _, tc := range []struct{ raw, want string }{
		{":3200", "http://192.168.1.1:3200"}, {"/ariang/", "http://192.168.1.1:8080/ariang/"}, {"/apps/example/", "http://192.168.1.1:8080/apps/example/"},
		{"/cgi-bin/luci/admin/services/test", ""}, {"/%63gi-bin/luci", ""}, {"/foo/%2e%2e/cgi-bin/luci", ""}, {"//example.com/", ""}, {"https://example.com/", ""}, {"http://127.0.0.1:1234", ""}, {"/ariang/#!/secret", ""}, {"/ui?token=secret", ""}, {":65536", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			if got := ddnstoEntryURL(tc.raw, "", "192.168.1.1", option); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}
func TestDdnstoInstalledEntryProviders(t *testing.T) {
	oldEntry, oldMeta := ddnstoEntryDir, ddnstoMetaDir
	ddnstoEntryDir = t.TempDir()
	ddnstoMetaDir = t.TempDir()
	defer func() { ddnstoEntryDir, ddnstoMetaDir = oldEntry, oldMeta }()
	apps := models.AppInstalledListResponse{}
	write := func(name, body string, flag bool) {
		flags := "[]"
		if flag {
			flags = `["entrysh"]`
		}
		if err := os.WriteFile(filepath.Join(ddnstoMetaDir, name+".json"), []byte(fmt.Sprintf(`{"name":%q,"flags":%s}`, name, flags)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ddnstoEntryDir, name+".sh"), []byte("#!/bin/sh\n[ \"$1\" = status ] || exit 1\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
		apps = append(apps, &models.AppInstalled{Name: name})
	}
	for i := 0; i < 110; i++ {
		name := fmt.Sprintf("plugin%d", i)
		write(name, fmt.Sprintf("printf '%%s' '%s'", fmt.Sprintf(`{"app":%q,"web":":9000"}`, name)), true)
	}
	write("rpcui", `printf '%s' '{"app":"rpcui","web":"/ui/","rpcPort":6800,"auth":{"token":"private"}}'`, true)
	write("wrong", `printf '%s' '{"app":"another","web":":9000"}'`, true)
	write("unregistered", `exit 99`, false)
	write("slow", `sleep 20`, true)
	write("huge", `head -c 40000 /dev/zero`, true)
	apps = append(apps, &models.AppInstalled{Name: "../../invalid"})
	start := time.Now()
	got := ddnstoReadEntries(context.Background(), apps, "192.168.1.1")
	if len(got) != 111 {
		t.Fatalf("got %d providers want 111", len(got))
	}
	if time.Since(start) > 6*time.Second {
		t.Fatal("time budget exceeded")
	}
	if string(got["rpcui"].RPCPort) != "6800" {
		t.Fatal("RPC capability lost")
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "private") {
		t.Fatal("credential escaped parser")
	}
}
