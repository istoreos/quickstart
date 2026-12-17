package sandboxboot

// Native fixture only: builds an actual signed Manager task on a dedicated
// freshly enabled v2 root. The public restore HTTP route remains closed.
import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestNativeRootRestoreTask(t *testing.T) {
	if os.Getenv("QS_NATIVE_ROOT_RESTORE") != "new-v2-root-20261201-r1" {
		t.Skip("fixed new disposable v2 root opt-in required")
	}
	text := func(path string) string {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(b))
	}
	if os.Geteuid() != 0 || text("/sys/class/dmi/id/product_serial") != "QS-M4-RESTORE-V2-20261201" || text("/sys/class/block/nvme0n1/device/serial") != "QS-M4-RESTORE-V2-ROO" || text("/sys/class/block/nvme0n1/size") != "16777216" {
		t.Fatal("dedicated VM/source fence failed")
	}
	root, _, e := (ownership.SandboxStore{}).Load()
	if e != nil || root == nil || root.Phase != "active" || root.Pool.Source.Key != "serial:QS-M4-RESTORE-V2-ROO" {
		t.Fatal("dedicated actual root required", e)
	}
	firmware, e := Audit(false)
	if e != nil || !firmware.RootRestoreCapable() || firmware.ID() != root.FirmwareID {
		t.Fatal("actual v2 firmware required", e)
	}
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, filepath.Join(BaseControl, "tasks"))
	old, e := tasks.Peek(root.TaskID)
	if e != nil || old.State != "succeeded" || old.Plan.Request.Action != "root-sandbox-enable" {
		t.Fatal("production enable task not confirmed", e)
	}
	id := os.Getenv("QS_NATIVE_ROOT_RESTORE_POINT")
	if !restorePointPattern.MatchString(id) {
		t.Fatal("exact point ID required")
	}
	var state struct {
		Records []struct {
			Point        map[string]any `json:"point"`
			SnapshotUUID string         `json:"snapshotUuid"`
			Root         *struct {
				Base BaseIdentity `json:"base"`
			} `json:"root"`
		} `json:"records"`
	}
	var pointDocument json.RawMessage
	if _, e = (statefile.Store{Path: ownership.RootRecoveryPath, Limit: 512 * 1024}).Load(&pointDocument); e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(pointDocument, &state); e != nil {
		t.Fatal(e)
	}
	var point map[string]any
	var snapshot string
	var base BaseIdentity
	for _, r := range state.Records {
		if r.Point["id"] == id && r.Root != nil {
			point = r.Point
			snapshot = r.SnapshotUUID
			base = r.Root.Base
		}
	}
	if point == nil {
		t.Fatal("point missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	request := RestoreIntent{Version: 1, TaskID: strings.Repeat("c", 64), Root: *root, PointID: id, SnapshotUUID: snapshot, Base: base, BeforeBootID: root.ObservedBootID, Phase: "requested", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if e = request.Validate(); e != nil {
		t.Fatal(e)
	}
	var plan execution.Plan
	e = tasks.WithHostLease(ctx, func(ctx context.Context) error {
		if e := CheckNoPendingRestore(); e != nil {
			return e
		}
		if _, e := Observe(ctx, *root); e != nil {
			return e
		}
		actual, e := SampleBase(ctx, *root)
		if e != nil {
			return e
		}
		if !base.Compatible(actual) {
			return errors.New("native restore base mismatch")
		}
		if e = checkRestorePoint(request); e != nil {
			return e
		}
		params := map[string]any{"rootTaskId": root.TaskID, "rootBootId": root.ObservedBootID, "rootSnapshotUuid": snapshot, "rootBase": base, "draft": map[string]any{"owner": "system", "sourceId": root.Volume.ID, "action": "restore", "pointId": id}, "source": map[string]any{"owner": "system", "id": root.Volume.ID, "resourceId": "lv:" + root.Volume.UUID, "kind": "root_overlay"}, "point": point}
		raw, e := json.Marshal(params)
		if e != nil {
			return e
		}
		plan, e = tasks.Preflight(ctx, writeguard.Request{Action: "recovery-restore", Targets: []writeguard.Target{{ID: "lv:" + root.Volume.UUID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin"}, Parameters: raw}, true)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	var rebootDone atomic.Bool
	steps := []execution.Step{{Name: "核实原根与点并保存外部恢复意图", Run: func(ctx context.Context) error {
		if _, e := Observe(ctx, *root); e != nil {
			return e
		}
		if e := checkRestorePoint(request); e != nil {
			return e
		}
		actual, e := SampleBase(ctx, *root)
		if e != nil {
			return e
		}
		if !base.Compatible(actual) {
			return errors.New("base changed")
		}
		request.TaskID = lease.TaskID(ctx)
		if _, e = (RestoreStore{}).Save(request, nil); e != nil {
			return e
		}
		_, e = (statefile.Store{Path: BaseControl + "/native-restore-task-r1.json", Limit: 16384}).Save(map[string]any{"taskId": request.TaskID, "pointId": id, "beforeBootId": request.BeforeBootID, "scope": "native owner fixture only"}, nil)
		return e
	}}, {Name: "持久等待真实重启后由不可变入口恢复", Run: func(context.Context) error { return nil }, Reboot: func(ctx context.Context) error {
		if lease.Held(ctx) {
			return errors.New("reboot still holds lease")
		}
		e := exec.CommandContext(ctx, "ubus", "call", "system", "reboot").Run()
		rebootDone.Store(true)
		return e
	}}}
	task, e := tasks.Submit(ctx, plan, "native-root-restore-v2-20261201-r1", true, steps)
	if e != nil {
		t.Fatal(e)
	}
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); {
		actual, e := tasks.Peek(task.ID)
		if e != nil {
			t.Fatal(e)
		}
		if actual.State == "failed" || actual.State == "interrupted" {
			t.Fatal(actual.State, actual.Error)
		}
		if actual.State == execution.AwaitingReboot && rebootDone.Load() {
			t.Log("original native restore task waiting after real reboot request", task.ID)
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("native restore task did not request reboot")
}
