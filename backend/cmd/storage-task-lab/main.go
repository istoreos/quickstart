// storage-task-lab validates only journal/process recovery on a test host.
// Its explicit synthetic resource never represents a real disk. It creates one
// marker in an exclusive task directory, and never runs storage commands.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"os"
	"path/filepath"
	"time"
)

type labReader struct{}

func (labReader) Snapshot(context.Context, bool) inventory.Snapshot {
	s := inventory.Snapshot{ReadState: inventory.Fresh, TopologyRevision: "synthetic-journal-lab-v1", Resources: []inventory.Resource{{ID: "journal-lab:marker", Name: "合成任务持久化测试", Kind: "disk", CurrentPath: "synthetic:no-device", Identity: inventory.Identity{Key: "synthetic:journal-lab", Reliable: true}, ReadState: inventory.Fresh, Revision: "1"}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		s.Sources = append(s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	return s
}

const dir = "/etc/quickstart/storage/task-lab-3d0a"

func main() {
	if len(os.Args) != 2 {
		panic("usage: storage-task-lab seed-crash|inspect|reconcile")
	}
	manager := execution.New(labReader{}, dir)
	switch os.Args[1] {
	case "seed-crash":
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			panic("exclusive lab directory already exists")
		}
		request := writeguard.Request{Action: "synthetic-journal-crash-test", Targets: []writeguard.Target{{ID: "journal-lab:marker", Mode: "erase"}}, Parameters: json.RawMessage(`{}`)}
		p, err := manager.Preflight(context.Background(), request, true)
		must(err)
		task, err := manager.Submit(context.Background(), p, "journal-lab-crash-3d0a", true, []execution.Step{{Name: "write-exclusive-marker", Run: func(context.Context) error {
			f, err := os.OpenFile(filepath.Join(dir, "effect"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = f.WriteString("one-effect-only\n")
			if err == nil {
				err = f.Sync()
			}
			f.Close()
			if err != nil {
				return err
			}
			os.Exit(73)
			return nil
		}}, {Name: "must-not-run", Run: func(context.Context) error {
			return os.WriteFile(filepath.Join(dir, "forbidden-effect"), []byte("bad"), 0600)
		}}})
		must(err)
		json.NewEncoder(os.Stdout).Encode(map[string]any{"fixture": "synthetic journal test only", "task": task.ID})
		for {
			time.Sleep(time.Second)
		}
	case "inspect":
		tasks, err := manager.List()
		must(err)
		raw, err := os.ReadFile(filepath.Join(dir, "effect"))
		must(err)
		if string(raw) != "one-effect-only\n" {
			panic("marker changed")
		}
		if _, err = os.Stat(filepath.Join(dir, "forbidden-effect")); !os.IsNotExist(err) {
			panic("unexpected later step")
		}
		must(json.NewEncoder(os.Stdout).Encode(tasks))
	case "reconcile":
		tasks, err := manager.List()
		must(err)
		if len(tasks) != 1 {
			panic("expected one task")
		}
		task, err := manager.Reconcile(context.Background(), tasks[0].ID, false, true)
		must(err)
		if task.State != "interrupted" || task.Steps[0].State != "unknown" || task.Steps[1].State != "not-run" {
			panic("wrong recovery")
		}
		must(json.NewEncoder(os.Stdout).Encode(task))
	default:
		panic("unknown lab mode")
	}
}
func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
