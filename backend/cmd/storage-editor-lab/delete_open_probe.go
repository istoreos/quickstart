package main

// A single-partition, owned-loop reproduction of a read probe arriving after
// the idle check. The reader has the same blockprobe token and O_RDONLY lifetime
// as SystemHost; it is bounded and never bypasses the production writer.
import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	qsservice "github.com/istoreos/quickstart/backend/service"
)

type heldReadSystem struct {
	readbackSystem
	part string
	hold bool
}

func (p heldReadSystem) RunBlock(ctx context.Context, phase, tool string, intent ext4.BlockIntent, args ...string) error {
	if tool == "parted" && len(args) >= 2 && args[len(args)-2] == "rm" && p.hold {
		release, err := blockprobe.Read(ctx)
		if err != nil {
			return err
		}
		file, err := os.Open(p.part)
		if err != nil {
			release()
			return err
		}
		readbackTrace("reader-open", map[string]any{"path": p.part})
		go func() {
			time.Sleep(3 * time.Second)
			_ = file.Close()
			release()
			readbackTrace("reader-closed", map[string]any{"path": p.part})
		}()
	}
	err := p.readbackSystem.RunBlock(ctx, phase, tool, intent, args...)
	_, nodeErr := os.Stat("/sys/class/block/" + filepath.Base(p.part))
	readbackTrace("node-after-command", map[string]any{"path": p.part, "exists": nodeErr == nil})
	return err
}

func deleteOpenProbe(mode string) {
	if os.Geteuid() != 0 {
		must(fmt.Errorf("root required"))
	}
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	must(err)
	if strings.TrimSpace(string(dmi)) != "QS-M5-GPT-20261202" {
		must(fmt.Errorf("owned GPT VM only"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	hold := !strings.HasPrefix(mode, "control")
	name := "m5-delete-open-" + mode + "-extra2"
	must(os.MkdirAll(labsource.BaseDir, 0700))
	path := filepath.Join(labsource.BaseDir, name+".img")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	must(err)
	must(file.Truncate(256 * 1024 * 1024))
	must(file.Close())
	must(labsource.Enroll(path))
	device := command(ctx, "losetup", "--find", "--show", "--partscan", path)
	if !strings.HasPrefix(device, "/dev/loop") {
		must(fmt.Errorf("owned loop required"))
	}
	command(ctx, "parted", "--script", device, "mklabel", "gpt", "mkpart", "probe", "ext4", "4MiB", "20MiB")
	part := device + "p1"
	command(ctx, "mkfs.ext4", "-F", part) // new disposable fixture only
	r := readbackReader{inventory.New(readbackHost{})}
	s := r.Snapshot(ctx, true)
	var disk, original inventory.Resource
	for _, v := range s.Resources {
		if v.Kind == "disk" && v.CurrentPath == device && v.Identity.Reliable && strings.HasPrefix(v.Identity.Key, "test-image:") {
			disk = v
		}
		if v.Kind == "partition" && v.CurrentPath == part {
			original = v
		}
	}
	if disk.ID == "" || original.ID == "" || len(original.Mounts) != 0 || disk.Protected || original.Protected {
		must(fmt.Errorf("fresh owned idle fixture required"))
	}
	tasks := execution.New(r, filepath.Join(labsource.BaseDir, name+"-tasks"))
	svc := ext4.New(r, tasks, heldReadSystem{part: part, hold: hold})
	svc.SetMountNamer(qsservice.NewDefaultNasDiskLifecycleService().GenerateMountPoint)
	ready, err := svc.InspectEditor(ctx, ext4.EditorScope{DiskID: disk.ID}, true)
	must(err)
	if ready.Ready == nil {
		must(fmt.Errorf("ready proof required"))
	}
	preview, err := svc.PreflightEditor(ctx, *ready.Ready, []ext4.EditorDraft{{ID: "delete-one", Kind: "delete", ResourceID: original.ID}}, true)
	must(err)
	task, err := svc.ApplyEditor(ctx, preview.Plan, name, preview.Confirmation, true, true, "")
	must(err)
	readbackTrace("accepted", map[string]any{"id": task.ID, "heldRead": hold, "device": device, "fixtureImage": path, "fixtureFormatCount": 1, "operations": 1})
	for task.State == "queued" || task.State == "running" {
		time.Sleep(200 * time.Millisecond)
		task, err = tasks.Get(task.ID)
		must(err)
	}
	readbackTrace("terminal", map[string]any{"id": task.ID, "state": task.State, "steps": task.Steps, "error": task.Error})
	if task.State != "succeeded" {
		os.Exit(1)
	}
}
