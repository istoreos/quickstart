package ext4

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGPTNamePreservesGeometryUUIDAndOtherEntries(t *testing.T) {
	for _, sector := range []uint64{512, 4096} {
		for _, name := range []string{"照片 与下载", `他说"你好"\archive`, "--help; print quit", strings.Repeat("🗂", 18)} {
			t.Run(name+string(rune(sector)), func(t *testing.T) {
				const size = 128 * 1024 * 1024
				image := gptImage(sector, size, map[uint32]Bounds{1: {2048, 4095}, 2: {8192, 12287}})
				path := filepath.Join(t.TempDir(), "disk.img")
				f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err = f.Truncate(size); err != nil {
					t.Fatal(err)
				}
				for offset, raw := range image.segments {
					if _, err = f.WriteAt(raw, offset); err != nil {
						t.Fatal(err)
					}
				}
				before, err := readGPT(f, sector, size)
				if err != nil {
					t.Fatal(err)
				}
				if err = writeGPTName(context.Background(), f, before, 2, name); err != nil {
					t.Fatal(err)
				}
				after, err := readGPT(f, sector, size)
				if err != nil {
					t.Fatal(err)
				}
				parts, err := after.Partitions()
				if err != nil || parts[1].Name != name {
					t.Fatal(parts, err)
				}
				if string(before.entry(2)[:56]) != string(after.entry(2)[:56]) {
					t.Fatal("name changed geometry, flags or UUID")
				}
				if err = before.Retained(after, []uint32{2}); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestGPTNameRejectsInvalidWithoutWrites(t *testing.T) {
	for _, value := range []string{strings.Repeat("a", 37), strings.Repeat("🗂", 19), "line\nbreak", "nul\x00byte", string([]byte{0xff})} {
		if _, err := partitionName(value); err == nil {
			t.Fatal("invalid name accepted", value)
		}
	}
	if name, err := partitionName("  照片  "); err != nil || name != "照片" {
		t.Fatal(name, err)
	}
}

func TestGPTNameCannotUseGeneralMaintenanceAuthority(t *testing.T) {
	for _, mode := range []string{"maintain", "system-runtime", "mount", "unmount", ""} {
		ctx := context.WithValue(context.Background(), editorExecutionKey{}, true)
		err := (System{}).RunBlock(ctx, "name", "gpt-name", BlockIntent{Source: inventory.Resource{Kind: "disk"}, GPTDigest: "bound", Request: writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: "system", Mode: mode}}}}, "1", "name")
		if err == nil || !strings.Contains(err.Error(), "GPT_NAME_SCOPE_INVALID") {
			t.Fatal(mode, err)
		}
	}
}

func TestEditorExplicitGrainAndNoMountAreSigned(t *testing.T) {
	r, p, s, _ := editorFixture(t, false)
	r.s.UsageRevision = usageHash()
	drafts := twoCreates()
	drafts[1].StartSector = "8192"
	drafts[2].StartSector = "73728"
	for i := 1; i < len(drafts); i++ {
		drafts[i].AlignmentMiB = 4
		drafts[i].NoMount = true
		drafts[i].MountPoint = ""
		drafts[i].PartitionName = "照片"
	}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	op := preview.Operations[1]
	if op.AlignmentMiB != 4 || !op.NoMount || op.MountPoint != "" || op.PartitionName != "照片" {
		t.Fatal(op)
	}
	for _, cap := range preview.Plan.Request.Capabilities {
		if cap == "mount" || cap == "ext4-mount" {
			t.Fatal("format-only requires mounting", cap)
		}
	}
	if len(p.calls) != 0 {
		t.Fatal("preflight wrote", p.calls)
	}
	drafts[1].StartSector = "2048"
	if _, err = s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true); err == nil {
		t.Fatal("4MiB start accepted 1MiB")
	}
}

func TestEditorNoMountExecutionLeavesFilesystemsAndBootConfigSeparate(t *testing.T) {
	r, p, s, tasks := runFixture(t)
	drafts := twoCreates()
	for i := 1; i < len(drafts); i++ {
		drafts[i].NoMount = true
		drafts[i].MountPoint = ""
	}
	preview, err := s.PreflightEditor(context.Background(), editorPlan(t, s), drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.ApplyEditor(context.Background(), preview.Plan, "editor-no-mount", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if result := done(t, tasks, task.ID); result.State != "succeeded" {
		t.Fatal(result, p.calls)
	}
	for _, call := range p.calls {
		if call == "mount" || strings.HasPrefix(call, "fstab true") {
			t.Fatal("unexpected mount/config", p.calls)
		}
	}
	for _, resource := range r.s.Resources {
		if len(resource.Mounts) > 0 {
			t.Fatal("mounted", resource)
		}
	}
}

func TestEditorDataDiskScopedIdlePreservesMountedSibling(t *testing.T) {
	r, _, s, _ := runFixture(t)
	for i := range r.s.Resources {
		if r.s.Resources[i].Kind == "partition" || r.s.Resources[i].Kind == "filesystem" {
			r.s.Resources[i].Mounts = []string{"/mnt/retained"}
		}
	}
	var free inventory.Resource
	for _, resource := range r.s.Resources {
		if resource.Kind == "unallocated-range" && resource.Extent.StartSector == "200001" {
			free = resource
		}
	}
	if free.ID == "" {
		t.Fatal("fixture range missing")
	}
	scope := EditorScope{DiskID: "disk", RangeID: free.ID}
	status, err := s.InspectEditor(context.Background(), scope, true)
	if err != nil || status.Ready == nil || status.Unmount != nil {
		t.Fatal(status, err)
	}
	params, _, err := s.compileEditor(context.Background(), r.Snapshot(context.Background(), true), scope, []EditorDraft{{ID: "new", Kind: "create", StartSector: "204800", Bytes: "16777216", NoMount: true}})
	if err != nil {
		t.Fatal(err)
	}
	w := editorRun{m: s, p: params, table: params.Before}
	if err = w.idle(context.Background(), r.Snapshot(context.Background(), true)); err != nil {
		t.Fatal("unchanged mounted sibling blocked scoped execution", err)
	}
}
