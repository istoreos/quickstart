// VM-only M07 evidence harness. Every write target must descend exclusively
// from this task's explicitly enrolled images. No physical disk is selected.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const mount = "/mnt/quickstart-m07-3d0a"

func enrolled(s inventory.Snapshot, id string, seen map[string]bool) bool {
	if seen[id] {
		return false
	}
	seen[id] = true
	defer delete(seen, id)
	r, ok := s.Resource(id)
	if !ok || !r.Identity.Reliable {
		return false
	}
	if r.Kind == "disk" {
		return r.Details["blockType"] == "loop" && strings.HasPrefix(r.Identity.Key, "test-image:")
	}
	if len(r.Parents) == 0 {
		return false
	}
	for _, id := range r.Parents {
		if !enrolled(s, id, seen) {
			return false
		}
	}
	return true
}
func command(ctx context.Context, name string, args ...string) (string, error) {
	raw, e := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if e != nil {
		return "", fmt.Errorf("%s: %w %s", name, e, string(raw))
	}
	return strings.TrimSpace(string(raw)), nil
}
func wait(ctx context.Context, m *execution.Manager, t execution.Task) (execution.Task, error) {
	for {
		latest, e := m.Get(t.ID)
		if e != nil {
			return latest, e
		}
		if latest.State != "queued" && latest.State != "running" {
			if latest.State != "succeeded" {
				return latest, errors.New(latest.Error)
			}
			return latest, nil
		}
		select {
		case <-ctx.Done():
			return latest, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
func makeImage(ctx context.Context, name string) (string, error) {
	image := filepath.Join(labsource.BaseDir, "m07-3d0a-"+name+".img")
	f, e := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return "", e
	}
	e = f.Truncate(4 * 1024 * 1024 * 1024)
	if e == nil {
		e = f.Sync()
	}
	f.Close()
	if e != nil {
		return "", e
	}
	if e = labsource.Enroll(image); e != nil {
		return "", e
	}
	return command(ctx, "losetup", "--find", "--show", "--partscan", image)
}
func findDevice(s inventory.Snapshot, device string) (inventory.Resource, error) {
	for _, r := range s.Resources {
		if r.Kind == "disk" && r.CurrentPath == device && enrolled(s, r.ID, map[string]bool{}) {
			return r, nil
		}
	}
	return inventory.Resource{}, errors.New("enrolled disk missing")
}
func session() string {
	raw, _ := os.ReadFile("/etc/quickstart/storage/m07-3d0a-tools/session")
	return strings.TrimSpace(string(raw))
}
func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "root and fixed operation required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	native := hostapp.Native{Reader: reader}
	store := hostapp.Store{Path: hostapp.StatePath}
	hosts := hostapp.New(reader, tasks, native, store)
	files := ext4.New(reader, tasks, ext4.System{})
	apps := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	layouts := purpose.New(reader, tasks, ext4.System{}, files, apps)
	layouts.SetHostReceiver(hosts)
	var result any
	var err error
	switch os.Args[1] {
	case "boot-inject":
		result, err = injectBoot(ctx)
	case "delayed-arrival":
		result, err = delayedArrival(ctx)
	case "reset-boot":
		result, err = resetBoot(ctx)
	case "restore-boot-images":
		result, err = restoreImages(ctx)
	case "prepare":
		var device string
		device, err = makeImage(ctx, "management")
		if err != nil {
			break
		}
		var r inventory.Resource
		r, err = findDevice(reader.Snapshot(ctx, true), device)
		if err != nil {
			break
		}
		var preview ext4.Preview
		preview, err = files.Preflight(ctx, []ext4.Draft{{Kind: "prepare-ext4-disk", ResourceID: r.ID, MountPoint: mount}}, true)
		if err != nil {
			break
		}
		var task execution.Task
		task, err = files.Apply(ctx, preview.Plan, "m07-3d0a-management-ext4", preview.Confirmation, true, true)
		if err == nil {
			task, err = wait(ctx, tasks, task)
		}
		result = map[string]any{"device": device, "task": task}
		if err == nil {
			device, err = makeImage(ctx, "layout")
			if err == nil {
				result.(map[string]any)["layoutDevice"] = device
			}
		}
	case "management", "resume":
		draft := hostapp.Draft{Kind: os.Args[1]}
		if draft.Kind == "management" {
			for _, r := range reader.Snapshot(ctx, true).Resources {
				if r.Kind == "filesystem" && strings.Join(r.Mounts, "|") == mount {
					draft.ResourceID = r.ID
					draft.MountPoint = mount
					draft.Path = mount + "/lighthost"
				}
			}
		}
		if draft.Kind != "resume" && !enrolled(reader.Snapshot(ctx, true), draft.ResourceID, map[string]bool{}) {
			err = errors.New("enrolled management target missing")
			break
		}
		var preview hostapp.Preview
		preview, err = hosts.Preflight(ctx, draft, true)
		if err != nil {
			result = map[string]any{"draft": draft}
			break
		}
		var task execution.Task
		task, err = hosts.Apply(ctx, preview.Plan, "m07-3d0a-"+os.Args[1]+"-"+fmt.Sprint(time.Now().UnixNano()), preview.Confirmation, true, true, session())
		if err == nil {
			task, err = wait(ctx, tasks, task)
		}
		result = map[string]any{"preview": preview, "task": task, "status": hosts.Status(ctx, session())}
	case "layout":
		image := filepath.Join(labsource.BaseDir, "m07-3d0a-layout.img")
		var devices string
		devices, err = command(ctx, "losetup", "-j", image)
		if err != nil {
			break
		}
		device, _, _ := strings.Cut(devices, ":")
		var r inventory.Resource
		r, err = findDevice(reader.Snapshot(ctx, true), device)
		if err != nil {
			break
		}
		draft := purpose.Draft{Kind: "prepare-purpose-layout", ResourceID: r.ID, MountPoint: "/mnt/quickstart-m07-3d0a-files", Uses: []purpose.Use{{Purpose: "files", Bytes: "536870912"}, {Purpose: "host", Bytes: "2147483648"}, {Purpose: "apps", Remaining: true}}}
		var preview purpose.Preview
		preview, err = layouts.Preflight(ctx, draft, true)
		if err != nil {
			break
		}
		var task execution.Task
		if preview.Plan == nil {
			err = fmt.Errorf("blocked: %v", preview.BlockedReasons)
			result = preview
			break
		}
		task, err = layouts.ApplyWithOwnerSession(ctx, *preview.Plan, "m07-3d0a-three-purpose-layout", preview.Confirmation, true, true, session())
		if err == nil {
			task, err = wait(ctx, tasks, task)
		}
		result = map[string]any{"preview": preview, "task": task, "status": hosts.Status(ctx, session()), "inventory": reader.Snapshot(ctx, true)}
	case "verify-contract":
		var st hostapp.State
		st, _, err = store.Load()
		if err != nil {
			break
		}
		if st.Pool == nil || st.Intent.Source == nil || !enrolled(reader.Snapshot(ctx, true), st.Pool.SourceID, map[string]bool{}) {
			err = errors.New("registered enrolled pool required")
			break
		}
		var pool hostapp.Pool
		pool, err = native.CreatePool(ctx, *st.Intent.Source, st.Pool.Name)
		result = map[string]any{"pool": pool, "scope": "existing enrolled Incus pool; native receiver verifies binding and completes owner metadata only; no format/PV/VG/LV creation"}
	case "inspect":
		result = map[string]any{"status": hosts.Status(ctx, session()), "inventory": reader.Snapshot(ctx, true)}
	case "guard":
		err = hostapp.GuardReady(ctx, store, native)
		result = map[string]any{"guardPassed": err == nil}
	case "binding":
		var b appvolume.Binding
		var st hostapp.State
		st, _, err = store.Load()
		b = st.Management
		result = b
	case "ack-interrupted":
		var history []execution.Task
		history, err = tasks.List()
		if err == nil {
			for _, t := range history {
				if t.State == "interrupted" {
					_, err = tasks.Reconcile(ctx, t.ID, true, true)
					if err != nil {
						break
					}
				}
			}
		}
	case "serve":
		err = serve(reader, tasks, hosts, layouts)
	default:
		err = errors.New("unknown fixed operation")
	}
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"result": result, "error": failure})
	if err != nil {
		os.Exit(2)
	}
}
