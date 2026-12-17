// Task-scoped VM fixture, never a production HTTP mutation authority.
// Destructive preparation accepts only newly exclusively-created image files.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
)

const toolsDir = "/etc/quickstart/storage/m08-3d0a-tools"

var case4kn bool

func fixtureName() string {
	if case4kn {
		return "fixture-4kn.json"
	}
	return "fixture.json"
}
func imagePrefix() string {
	if case4kn {
		return "m08-3d0a-4kn-"
	}
	return "m08-3d0a-"
}
func sectorString() string {
	if case4kn {
		return "4096"
	}
	return "512"
}
func initialArray() string {
	if case4kn {
		return "/dev/md126"
	}
	return "/dev/md125"
}
func mountPoint() string {
	if case4kn {
		return "/mnt/quickstart-m08-3d0a-4kn"
	}
	return "/mnt/quickstart-m08-3d0a"
}

type fixture struct {
	Images  []string `json:"images"`
	Members []string `json:"members"`
	Array   string   `json:"array"`
	UUID    string   `json:"uuid"`
	Mount   string   `json:"mount"`
	Hash    string   `json:"hash"`
}

func command(ctx context.Context, tool string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, tool, args...)
	raw, e := cmd.CombinedOutput()
	if e != nil {
		return string(raw), fmt.Errorf("%s: %w: %s", tool, e, raw)
	}
	return strings.TrimSpace(string(raw)), nil
}
func save(f fixture) error {
	raw, e := json.Marshal(f)
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(toolsDir, fixtureName()), raw, 0600)
}
func load() (fixture, error) {
	var f fixture
	raw, e := os.ReadFile(filepath.Join(toolsDir, fixtureName()))
	if e == nil {
		e = json.Unmarshal(raw, &f)
	}
	if e != nil {
		return f, e
	}
	if len(f.Images) != 2 || len(f.Members) != 2 || !strings.HasPrefix(f.Array, "/dev/md") || f.Mount != mountPoint() {
		return f, errors.New("fixture invalid")
	}
	for _, path := range f.Images {
		if !strings.HasPrefix(path, "/etc/quickstart/storage/test-disks/m08-3d0a-") {
			return f, errors.New("unowned fixture")
		}
	}
	return f, nil
}
func own(r inventory.Resource, s inventory.Snapshot) bool {
	seen := map[string]bool{}
	var visit func(inventory.Resource) bool
	visit = func(x inventory.Resource) bool {
		if seen[x.ID] {
			return false
		}
		seen[x.ID] = true
		if x.Kind == "disk" {
			key, e := labsource.Verify(x.Details["kernelName"])
			if e != nil || key != x.Identity.Key {
				return false
			}
			raw, e := os.ReadFile("/sys/class/block/" + x.Details["kernelName"] + "/loop/backing_file")
			return e == nil && strings.HasPrefix(strings.TrimSpace(string(raw)), "/etc/quickstart/storage/test-disks/m08-3d0a-")
		}
		if len(x.Parents) == 0 {
			return false
		}
		for _, id := range x.Parents {
			p, ok := s.Resource(id)
			if !ok || !visit(p) {
				return false
			}
		}
		return true
	}
	return visit(r)
}
func prepare(ctx context.Context) (any, error) {
	if e := os.MkdirAll(toolsDir, 0700); e != nil {
		return nil, e
	}
	if _, e := os.Lstat(filepath.Join(toolsDir, fixtureName())); !os.IsNotExist(e) {
		return nil, errors.New("existing fixture; no replay")
	}
	f := fixture{Array: initialArray(), Mount: mountPoint()}
	if _, e := os.Stat(f.Array); !os.IsNotExist(e) {
		return nil, errors.New("reserved MD slot occupied")
	}
	for _, suffix := range []string{"one", "two"} {
		path := "/etc/quickstart/storage/test-disks/" + imagePrefix() + suffix + ".img"
		file, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		e = file.Truncate(256 * 1024 * 1024)
		file.Close()
		if e != nil {
			return nil, e
		}
		if e = labsource.Enroll(path); e != nil {
			return nil, e
		}
		device, e := command(ctx, "losetup", "--find", "--show", "--sector-size", sectorString(), path)
		if e != nil {
			return nil, e
		}
		f.Images = append(f.Images, path)
		f.Members = append(f.Members, device)
	}
	if e := save(f); e != nil {
		return nil, e
	}
	if _, e := command(ctx, "mdadm", "--create", f.Array, "--metadata=1.2", "--level=raid1", "--raid-devices=2", "--homehost=any", "--run", f.Members[0], f.Members[1]); e != nil {
		return f, e
	}
	for i := 0; i < 120; i++ {
		raw, e := os.ReadFile("/sys/class/block/" + filepath.Base(f.Array) + "/md/sync_action")
		if e != nil {
			return f, e
		}
		if strings.TrimSpace(string(raw)) == "idle" {
			break
		}
		time.Sleep(time.Second)
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	for _, r := range snapshot.Resources {
		if r.CurrentPath == f.Array && r.Kind == "md" && own(r, snapshot) {
			f.UUID = r.Identity.UUID
		}
	}
	if f.UUID == "" {
		return f, errors.New("new MD identity not verified")
	}
	if e := save(f); e != nil {
		return f, e
	}
	if _, e := command(ctx, "mkfs.ext4", "-F", f.Array); e != nil {
		return f, e
	}
	if e := os.Mkdir(f.Mount, 0755); e != nil {
		return f, e
	}
	if _, e := command(ctx, "mount", f.Array, f.Mount); e != nil {
		return f, e
	}
	payload := []byte(strings.Repeat("quickstart M08 task-owned RAID fixture\n", 4096))
	file, e := os.OpenFile(filepath.Join(f.Mount, "sentinel"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return f, e
	}
	_, e = file.Write(payload)
	if e == nil {
		e = file.Sync()
	}
	file.Close()
	if e != nil {
		return f, e
	}
	sum := sha256.Sum256(payload)
	f.Hash = hex.EncodeToString(sum[:])
	return f, save(f)
}
func operate(ctx context.Context, mode string) (any, error) {
	f, e := load()
	if e != nil {
		return nil, e
	}
	if mode == "restore-images" {
		return restoreFixtureImages(ctx, f)
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	var array inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && r.CurrentPath == f.Array && r.Identity.UUID == f.UUID && own(r, snapshot) {
			array = r
		}
	}
	if mode == "restore" || mode == "restore-config-fault" {
		return selectedRestore(ctx, f, reader, array, mode == "restore-config-fault")
	}
	if array.ID == "" {
		return nil, errors.New("fixture array missing/changed")
	}
	manager := execution.New(reader, "/etc/quickstart/storage/tasks")
	svc := maintenance.New(reader, manager, maintenance.Native{Reader: reader}, maintenance.StatePath)
	if mode == "verify" {
		dir, e := appmount.Open(f.Mount, true)
		if e != nil {
			return nil, e
		}
		dir.Close()
		if _, e = command(ctx, "mount", "-o", "ro", f.Array, f.Mount); e != nil {
			return nil, e
		}
		raw, e := os.ReadFile(filepath.Join(f.Mount, "sentinel"))
		if e != nil {
			return nil, e
		}
		sum := sha256.Sum256(raw)
		hash := hex.EncodeToString(sum[:])
		if hash != f.Hash {
			return nil, errors.New("fixture file changed")
		}
		if _, e = command(ctx, "umount", f.Mount); e != nil {
			return nil, e
		}
		return map[string]any{"array": array, "hash": hash}, nil
	}
	if mode == "crash-window" {
		return crashWindow(ctx, array, reader)
	}
	if mode == "verify-window" {
		return verifyWindow(ctx, array, reader)
	}
	if mode == "inspect" {
		st, e := svc.State()
		return map[string]any{"fixture": f, "array": array, "maintenance": st}, e
	}
	if mode == "check" || mode == "repair" {
		preview, e := svc.Preview(ctx, array.ID, mode, true)
		if e != nil {
			return nil, e
		}
		task, e := svc.Apply(ctx, maintenance.Apply{Preview: preview, Key: "m08-3d0a-" + mode + "-" + time.Now().UTC().Format("20060102T150405"), Confirm: array.Identity.Key}, true)
		if e != nil {
			return nil, e
		}
		for {
			task, e = manager.Get(task.ID)
			if e != nil {
				return nil, e
			}
			if task.State != "running" && task.State != "queued" {
				break
			}
			select {
			case <-ctx.Done():
				return task, ctx.Err()
			case <-time.After(time.Second):
			}
		}
		if task.State != "succeeded" {
			return task, errors.New("maintenance did not succeed")
		}
		raw, e := os.ReadFile(filepath.Join(f.Mount, "sentinel"))
		if e != nil {
			return task, e
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != f.Hash {
			return task, errors.New("data changed")
		}
		return map[string]any{"task": task, "fileHash": f.Hash}, nil
	}
	return nil, errors.New("unknown mode")
}
func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "root and explicit mode required")
		os.Exit(1)
	}
	duration := 15 * time.Minute
	if os.Args[1] == "serve" {
		duration = 24 * time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	var value any
	var e error
	mode := os.Args[1]
	case4kn = strings.HasSuffix(mode, "-4kn")
	mode = strings.TrimSuffix(mode, "-4kn")
	if mode == "prepare" {
		value, e = prepare(ctx)
	} else if mode == "serve" {
		e = serveCare(ctx)
	} else {
		value, e = operate(ctx, mode)
	}
	result := map[string]any{"result": value, "status": "passed", "scope": "enrolled task images and native maintenance only, not physical media"}
	if e != nil {
		result["status"] = "failed"
		result["error"] = e.Error()
	}
	_ = json.NewEncoder(os.Stdout).Encode(result)
	if e != nil {
		os.Exit(1)
	}
}
