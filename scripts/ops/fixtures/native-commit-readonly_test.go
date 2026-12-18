// Compiled only as a test overlay in sandboxapp. Never installed as a service
// or guard; this is candidate-code qualification on the retained E3 guest.
package sandboxapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestNativeCommitReadOnly(t *testing.T) {
	boot := os.Getenv("QS_E3_COMMIT_BOOT")
	if boot == "" {
		t.Skip("explicit dedicated E3 identity required")
	}
	if boot != "53723363-a564-46a8-a9aa-4112d1e35dd2" || os.Geteuid() != 0 {
		t.Fatal("unapproved native scope")
	}
	for file, expected := range map[string]string{
		"/sys/class/dmi/id/product_serial": "QS-M5-ROOTMAINT-20261204",
		"/proc/sys/kernel/random/boot_id":  boot,
	} {
		raw, err := os.ReadFile(file)
		if err != nil || strings.TrimSpace(string(raw)) != expected {
			t.Fatal("foreign guest or boot")
		}
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.Phase != "active" || root.ObservedBootID != boot || root.TaskID != "bceec8f90813c5ae305c9822db89942f8d6ce80e588eb5c0b4bdd44c3c891164" || root.Pool.Source.Key != "serial:QS-M5-ROOTMAINT-BATC" {
		t.Fatal("original owner not verified")
	}
	paths := []string{ownership.SandboxPath, ownership.RootRecoveryPath, ownership.RootMaintenancePath,
		"/etc/config/fstab", "/overlay/upper/etc/config/fstab", "/etc/config/dockerd",
		"/etc/quickstart/storage/system-volumes.json", "/etc/quickstart/storage/root-base-generation.json",
		"/etc/quickstart/storage/docker.json", "/ext_overlay/.quickstart-root.json",
		"/root/qs-native-root-anchor", "/mnt/volume-9ad5d41e622ee95031e781ae/docker/qs-rootqual-postpoint"}
	tasks, err := filepath.Glob("/etc/quickstart/storage/tasks/*.json")
	if err != nil || len(tasks) != 9 {
		t.Fatal("original nine tasks unavailable")
	}
	paths = append(paths, tasks...)
	before := make([][]byte, len(paths))
	for i, file := range paths {
		before[i], err = os.ReadFile(file)
		if err != nil {
			t.Fatal("original evidence unreadable", err)
		}
	}
	defer func() {
		for i, file := range paths {
			after, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(before[i], after) {
				t.Errorf("read-only qualification changed original control: %s", file)
			}
		}
	}()
	err = execution.New(nil, "/etc/quickstart/storage/tasks").WithHostLease(context.Background(), func(ctx context.Context) error {
		return checkCommitContent(ctx, root.BaseUUID)
	})
	if err == nil || !strings.HasPrefix(err.Error(), "ROOT_COMMIT_RETAINED_DOCKER_SOURCE_UNSUPPORTED:") {
		t.Fatal("expected verified original Docker refusal", err)
	}
	raw, _ := json.Marshal(map[string]any{"status": "passed-candidate-content-source-readonly-refusal", "reason": err.Error(), "originalTaskCount": len(tasks), "bootId": boot, "applyCount": 0, "rebootCount": 0})
	fmt.Println("QS_NATIVE_COMMIT_READONLY " + string(raw))
}
