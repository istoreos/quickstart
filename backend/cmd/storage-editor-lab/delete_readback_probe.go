package main

// Owned native timing diagnostic. No device argument; only the frozen-source
// COW batch in the dedicated GPT VM is eligible. Never formats or reboots.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	qsservice "github.com/istoreos/quickstart/backend/service"
)

var readbackTraceMu sync.Mutex

func readbackTrace(event string, fields map[string]any) {
	fields["event"], fields["at"] = event, time.Now().UTC().Format(time.RFC3339Nano)
	readbackTraceMu.Lock()
	defer readbackTraceMu.Unlock()
	_ = json.NewEncoder(os.Stdout).Encode(fields)
}

type readbackHost struct{ inventory.SystemHost }

func (h readbackHost) Output(ctx context.Context, tool string, args ...string) ([]byte, error) {
	start := time.Now()
	raw, err := h.SystemHost.Output(ctx, tool, args...)
	message := ""
	if err != nil {
		message = err.Error()
	}
	readbackTrace("probe", map[string]any{"tool": tool, "ms": time.Since(start).Milliseconds(), "bytes": len(raw), "error": message})
	return raw, err
}

type readbackReader struct{ collector *inventory.Collector }

func (r readbackReader) Snapshot(ctx context.Context, force bool) inventory.Snapshot {
	start := time.Now()
	s := r.collector.Snapshot(ctx, force)
	paths := []string{}
	for _, resource := range s.Resources {
		if resource.Kind == "partition" && strings.HasPrefix(resource.CurrentPath, "/dev/nvme0n1p") {
			paths = append(paths, resource.CurrentPath)
		}
	}
	nodes, _ := filepath.Glob("/sys/class/block/nvme0n1p*")
	readbackTrace("snapshot", map[string]any{"ms": time.Since(start).Milliseconds(), "state": s.ReadState, "sources": s.Sources, "inventoryPartitions": paths, "sysfsNodes": nodes})
	return s
}

type readbackSystem struct{ ext4.System }

func (p readbackSystem) RunBlock(ctx context.Context, phase, tool string, intent ext4.BlockIntent, args ...string) error {
	start := time.Now()
	err := p.System.RunBlock(ctx, phase, tool, intent, args...)
	message := ""
	if err != nil {
		message = err.Error()
	}
	readbackTrace("command", map[string]any{"tool": tool, "args": args, "ms": time.Since(start).Milliseconds(), "error": message})
	return err
}

func deleteReadbackProbe(suffix string) {
	if os.Geteuid() != 0 {
		must(fmt.Errorf("root required"))
	}
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	must(err)
	if strings.TrimSpace(string(dmi)) != "QS-M5-GPT-20261202" {
		must(fmt.Errorf("owned GPT VM only"))
	}
	// Claim a private one-shot marker; never reuse an existing diagnostic VM.
	f, err := os.OpenFile("/tmp/qs-m5-delete-readback-used"+suffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	must(f.Close())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	r := readbackReader{inventory.New(readbackHost{})}
	s := r.Snapshot(ctx, true)
	var disk inventory.Resource
	for _, resource := range s.Resources {
		if resource.Kind == "disk" && resource.CurrentPath == "/dev/nvme0n1" && resource.Identity.Key == "serial:QS-M5-GPT-BATCH" {
			disk = resource
		}
	}
	if disk.ID == "" || disk.Protected || disk.ReadOnly || disk.Capacity.BlockBytes == nil || *disk.Capacity.BlockBytes != "8589934592" {
		must(fmt.Errorf("exact dedicated COW batch required"))
	}
	parts := []inventory.Resource{}
	for _, resource := range s.Resources {
		if resource.Kind == "partition" && len(resource.Parents) == 1 && resource.Parents[0] == disk.ID {
			if len(resource.Mounts) != 0 {
				must(fmt.Errorf("real unmount prerequisite required"))
			}
			parts = append(parts, resource)
		}
	}
	expectedParts := 128
	if suffix == "-concurrent" {
		expectedParts = 64
	}
	if len(parts) != expectedParts {
		must(fmt.Errorf("expected original-partition fixture required"))
	}
	sort.Slice(parts, func(i, j int) bool {
		a, _ := strconv.Atoi(parts[i].Details["partitionNumber"])
		b, _ := strconv.Atoi(parts[j].Details["partitionNumber"])
		return a < b
	})
	if suffix == "-concurrent" {
		for _, part := range parts {
			number, e := strconv.Atoi(part.Details["partitionNumber"])
			if e != nil || number < 65 || number > 128 {
				must(fmt.Errorf("preserve prior deletion scope"))
			}
		}
		go func() {
			for ctx.Err() == nil {
				r.Snapshot(ctx, true)
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}
	dir := "/overlay/upper/etc/quickstart/storage/m5-delete-readback-tasks" + suffix
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		must(fmt.Errorf("preserve existing diagnostic tasks"))
	}
	tasks := execution.New(r, dir)
	svc := ext4.New(r, tasks, readbackSystem{})
	svc.SetMountNamer(qsservice.NewDefaultNasDiskLifecycleService().GenerateMountPoint)
	ready, err := svc.InspectEditor(ctx, ext4.EditorScope{DiskID: disk.ID}, true)
	must(err)
	if ready.Ready == nil {
		must(fmt.Errorf("idle ready proof required"))
	}
	// No create or format phase: minimises the original 256-operation failure.
	drafts := []ext4.EditorDraft{}
	for _, part := range parts[:64] {
		drafts = append(drafts, ext4.EditorDraft{ID: "delete-" + part.Details["partitionNumber"], Kind: "delete", ResourceID: part.ID})
	}
	preview, err := svc.PreflightEditor(ctx, *ready.Ready, drafts, true)
	must(err)
	task, err := svc.ApplyEditor(ctx, preview.Plan, "m5-delete-readback-extra2"+suffix, preview.Confirmation, true, true, "")
	must(err)
	readbackTrace("accepted", map[string]any{"id": task.ID, "operations": 64})
	for task.State == "queued" || task.State == "running" {
		time.Sleep(time.Second)
		task, err = tasks.Get(task.ID)
		must(err)
	}
	readbackTrace("terminal", map[string]any{"id": task.ID, "state": task.State, "steps": task.Steps, "error": task.Error})
	if task.State != "succeeded" {
		os.Exit(1)
	}
}
