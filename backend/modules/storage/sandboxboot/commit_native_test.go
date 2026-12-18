package sandboxboot

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Opt-in native qualification only. No stage/install/clear method is invoked.
// A caller must bind this already-owned disposable VM's actual kernel boot.
func TestNativeCommitContentReadOnlyQualification(t *testing.T) {
	boot := os.Getenv("QS_NATIVE_COMMIT_BOOT")
	if boot == "" {
		t.Skip("explicit disposable VM boot required")
	}
	if !baseUUIDPattern.MatchString(boot) || os.Geteuid() != 0 {
		t.Fatal("native scope required")
	}
	dmi, e := os.ReadFile("/sys/class/dmi/id/product_serial")
	if e != nil || strings.TrimSpace(string(dmi)) != "QS-M4-COMMIT-20261201" {
		t.Fatal("dedicated VM required")
	}
	actual, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil || strings.TrimSpace(string(actual)) != boot {
		t.Fatal("boot changed")
	}
	root, _, e := (ownership.SandboxStore{}).Load()
	if e != nil || root == nil || root.Phase != "active" || root.ObservedBootID != boot {
		t.Fatal("active original root required", e)
	}
	paths := []string{ownership.SandboxPath, ownership.RootRecoveryPath, filepath.Join(BaseControl, "system-volumes.json"), baseGenerationPath, filepath.Join(BaseControl, "tasks", root.TaskID+".json"), "/ext_overlay/" + ".quickstart-root.json", "/root/qs-f4c-root-change", "/mnt/f4c-after/f4c-peer", "/mnt/f4c-new/f4c-new-peer"}
	before := make([][]byte, len(paths))
	for i, p := range paths {
		before[i], e = os.ReadFile(p)
		if e != nil {
			t.Fatal("fixture unreadable", e)
		}
	}
	if _, e = os.Stat(ownership.RootMaintenancePath); !os.IsNotExist(e) {
		t.Fatal("existing maintenance must be preserved")
	}
	e = execution.New(nil, filepath.Join(BaseControl, "tasks")).WithHostLease(context.Background(), func(ctx context.Context) error { return CheckCommitContent(ctx) })
	if e != nil {
		t.Fatal(e)
	}
	for i, p := range paths {
		after, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(before[i], after) {
			t.Fatal("read-only qualification changed fixture", e)
		}
	}
	if _, e = os.Stat(ownership.RootMaintenancePath); !os.IsNotExist(e) {
		t.Fatal("qualification created an intent")
	}
}
