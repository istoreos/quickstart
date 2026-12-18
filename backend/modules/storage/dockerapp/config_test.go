package dockerapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeServiceAdmissionPreservesVendorAndCustomizedScripts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dockerd")
	native := Native{Init: path}
	for _, tc := range []struct {
		script  string
		allowed bool
	}{
		{"procd_set_param command /usr/bin/dockerd\n" + `procd_set_param command /usr/bin/dockerd --config-file="${DOCKERD_CONF}"` + "\n", true},
		{"procd_set_param command /usr/libexec/quickstart-storage-guard run\n" + `procd_set_param command /usr/libexec/quickstart-storage-guard run --config-file="${DOCKERD_CONF}"` + "\n", true},
		{"procd_set_param command /usr/bin/dockerd --containerd=/another/socket\n" + `procd_set_param command /usr/bin/dockerd --config-file="${DOCKERD_CONF}"` + "\n", true},
	} {
		if err := os.WriteFile(path, []byte(tc.script), 0700); err != nil {
			t.Fatal(err)
		}
		err := native.checkInit()
		actual, readErr := os.ReadFile(path)
		if readErr != nil || string(actual) != tc.script {
			t.Fatal("native script was changed", readErr)
		}
		if _, e := os.Stat(path + ".quickstart-before-guard"); !os.IsNotExist(e) {
			t.Fatal("unexpected third-party backup", e)
		}
		if (err == nil) != tc.allowed {
			t.Fatal(tc.script, err)
		}
	}
}
