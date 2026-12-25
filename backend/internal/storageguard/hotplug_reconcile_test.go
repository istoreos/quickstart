package storageguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestMissingSystemRegistrationKeepsOldVGProtectionAndDoesNotBlockHostApp(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-reconcile-vgs-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	systemList := filepath.Join(dir, "system.list")
	appList := filepath.Join(dir, "app.list")
	oldVG := strings.Repeat("a", 32) + "\n"
	if err := os.WriteFile(systemList, []byte(oldVG), 0600); err != nil {
		t.Fatal(err)
	}
	system := ownership.Store{Path: filepath.Join(dir, "system-volumes.json"), VGListPath: systemList}
	app := hostapp.Store{Path: filepath.Join(dir, "lighthost.json"), VGListPath: appList}
	if err := reconcileOwnedVGLists(system, app, systemList, appList); err == nil {
		t.Fatal("lost system registration was accepted")
	}
	actual, err := os.ReadFile(systemList)
	if err != nil || string(actual) != oldVG {
		t.Fatalf("old VG protection changed: %q, %v", actual, err)
	}
	if actual, err := os.ReadFile(appList); err != nil || len(actual) != 0 {
		t.Fatalf("healthy host-app projection was blocked: %q, %v", actual, err)
	}
}

func TestReconcileDistinguishesExplicitEmptyFromCorruptRegistration(t *testing.T) {
	for _, tc := range []struct {
		name, registry string
		wantError      bool
		wantList       string
	}{
		{"explicit empty", `{"version":1,"pools":[],"volumes":[]}`, false, ""},
		{"corrupt", `{`, true, strings.Repeat("a", 32) + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "quickstart-reconcile-state-*")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			systemList := filepath.Join(dir, "system.list")
			appList := filepath.Join(dir, "app.list")
			if err := os.WriteFile(systemList, []byte(strings.Repeat("a", 32)+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			system := ownership.Store{Path: filepath.Join(dir, "system-volumes.json"), VGListPath: systemList}
			if err := os.WriteFile(system.Path, []byte(tc.registry), 0600); err != nil {
				t.Fatal(err)
			}
			app := hostapp.Store{Path: filepath.Join(dir, "lighthost.json"), VGListPath: appList}
			err = reconcileOwnedVGLists(system, app, systemList, appList)
			if (err != nil) != tc.wantError {
				t.Fatalf("reconcile error=%v, wantError=%v", err, tc.wantError)
			}
			actual, err := os.ReadFile(systemList)
			if err != nil || string(actual) != tc.wantList {
				t.Fatalf("system list=%q, err=%v", actual, err)
			}
			if actual, err := os.ReadFile(appList); err != nil || len(actual) != 0 {
				t.Fatalf("host-app list=%q, err=%v", actual, err)
			}
		})
	}
}

func TestMissingHostAppStateKeepsItsVGWithoutBlockingSystem(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-reconcile-hostapp-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	systemList := filepath.Join(dir, "system.list")
	appList := filepath.Join(dir, "app.list")
	oldVG := strings.Repeat("b", 32) + "\n"
	if err := os.WriteFile(appList, []byte(oldVG), 0600); err != nil {
		t.Fatal(err)
	}
	system := ownership.Store{Path: filepath.Join(dir, "system-volumes.json"), VGListPath: systemList}
	if err := os.WriteFile(system.Path, []byte(`{"version":1,"pools":[],"volumes":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	app := hostapp.Store{Path: filepath.Join(dir, "lighthost.json"), VGListPath: appList}
	if err := reconcileOwnedVGLists(system, app, systemList, appList); err == nil {
		t.Fatal("missing host-app state was accepted")
	}
	if actual, err := os.ReadFile(systemList); err != nil || len(actual) != 0 {
		t.Fatalf("system projection was blocked: %q, %v", actual, err)
	}
	if actual, err := os.ReadFile(appList); err != nil || string(actual) != oldVG {
		t.Fatalf("host-app VG protection changed: %q, %v", actual, err)
	}
}
