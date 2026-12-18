package ext4

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type mbrEditorProvider struct {
	*editorProvider
	probeErr error
}

func (p *mbrEditorProvider) EnsureNoAutoMountFilesystem(ctx context.Context, uuid, target, filesystem string) (bool, error) {
	if !dataFilesystemUUID(filesystem, uuid) {
		return false, errors.New("UUID_INVALID")
	}
	return p.fakeProvider.EnsureNoAutoMount(ctx, uuid, target)
}

func (p *mbrEditorProvider) MBR(ctx context.Context, disk inventory.Resource) (MBR, error) {
	if p.probeErr != nil {
		return MBR{}, p.probeErr
	}
	s := p.reader.Snapshot(ctx, true)
	size, sector, err := geometry(disk)
	if err != nil {
		return MBR{}, err
	}
	image := mbrImage(sector, nil)
	image.size = int64(size)
	fsTypes := map[uint32]string{}
	uuids := map[uint32]string{}
	for _, r := range s.Resources {
		if r.Kind != "partition" || len(r.Parents) != 1 || r.Parents[0] != disk.ID {
			continue
		}
		n, _ := integer(r.Details["partitionNumber"])
		if n < 1 || n > 4 {
			continue
		}
		b, err := boundsFor(r, sector)
		if err != nil {
			return MBR{}, err
		}
		slot := image.segments[0][446+16*(n-1) : 462+16*(n-1)]
		slot[4] = 0x83
		if r.Filesystem == "vfat" {
			slot[4] = 0x0c
		} else if r.Filesystem == "ntfs" || r.Filesystem == "exfat" {
			slot[4] = 0x07
		}
		binary.LittleEndian.PutUint32(slot[8:12], uint32(b.Start))
		binary.LittleEndian.PutUint32(slot[12:16], uint32(b.End-b.Start+1))
		fsTypes[uint32(n)], uuids[uint32(n)] = r.Filesystem, r.Details["filesystemUUID"]
	}
	table, err := readMBR(image, sector, size)
	for i, part := range table.Partitions {
		table.Partitions[i].Filesystem, table.Partitions[i].UUID = fsTypes[part.Number], uuids[part.Number]
	}
	return table, err
}

func mbrEditorFixture(t *testing.T, kind string, mounted bool) (*fakeReader, *mbrEditorProvider, *Service, *execution.Manager) {
	t.Helper()
	r, p, _, _ := editorFixture(t, false)
	s, _ := mbrSnapshot(t)
	r.s = s
	r.s.Resources[0].Details["majorMinor"] = "7:0"
	r.s.Resources[1].Details["majorMinor"] = "7:1"
	r.s.Resources[2].Details = map[string]string{"majorMinor": "7:1"}
	r.s.Resources[1].Filesystem, r.s.Resources[2].Filesystem = kind, kind
	if kind != "ext4" {
		uuid := "1234-ABCD"
		if kind == "ntfs" {
			uuid = "0123456789ABCDEF"
		}
		r.s.Resources[1].Details["filesystemUUID"], r.s.Resources[2].Identity.UUID = uuid, uuid
	}
	if mounted {
		r.s.Resources[1].Mounts, r.s.Resources[2].Mounts = []string{"/mnt/data"}, []string{"/mnt/data"}
		r.s.Resources[2].Details["mountRecords"] = inventory.MountRecords([]byte(fmt.Sprintf("42 1 7:1 / /mnt/data rw - %s /dev/sdb1 rw\n", kind)), "7:1")
	}
	ep := &mbrEditorProvider{editorProvider: p}
	tasks := execution.New(r, t.TempDir())
	service := New(r, tasks, ep)
	service.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/data", nil })
	return r, ep, service, tasks
}

func TestMBREditorPreparationUsesOriginalUnmountAndPreservesFilesUUIDAndConfig(t *testing.T) {
	for _, fs := range []string{"ext4", "vfat", "ntfs", "exfat"} {
		t.Run(fs, func(t *testing.T) {
			r, p, service, tasks := mbrEditorFixture(t, fs, true)
			oldFiles, oldUUID := p.fileData, r.s.Resources[2].Identity.UUID
			before, err := p.MBR(context.Background(), r.s.Resources[0])
			if err != nil {
				t.Fatal(err)
			}
			view, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RebuildGPT: true}, true)
			if err != nil || view.Unmount == nil || view.Ready != nil || len(p.calls) != 0 {
				t.Fatal(view, err, p.calls)
			}
			key := "mbr-preparation-" + fs
			task, err := service.Apply(context.Background(), view.Unmount.Plan, key, view.Unmount.Confirmation, true, true)
			if err != nil {
				t.Fatal(err)
			}
			if result := done(t, tasks, task.ID); result.State != "succeeded" {
				t.Fatal(result)
			}
			after, err := p.MBR(context.Background(), r.s.Resources[0])
			if err != nil || after.Digest != before.Digest || p.fileData != oldFiles || r.s.Resources[2].Identity.UUID != oldUUID || strings.Join(p.calls, ",") != "unmount" {
				t.Fatal("ordinary MBR unmount changed data or config", err, p.calls)
			}
			again, err := service.Apply(context.Background(), view.Unmount.Plan, key, view.Unmount.Confirmation, true, true)
			if err != nil || again.ID != task.ID || len(p.calls) != 1 {
				t.Fatal("original key replayed effects", err)
			}
			ready, err := service.InspectEditor(context.Background(), view.Scope, true)
			if err != nil || ready.Ready == nil || ready.Unmount != nil {
				t.Fatal(ready, err)
			}
			if _, err = service.PreflightEditor(context.Background(), *ready.Ready, []EditorDraft{{ID: "delete", Kind: "delete", ResourceID: "part"}}, true); err == nil || !strings.Contains(err.Error(), "MBR_GPT_STAGE_REQUIRED") {
				t.Fatal("preparation alone opened incomplete layout execution", err)
			}
			if fs != "ext4" {
				if _, err := service.Preflight(context.Background(), []Draft{{Kind: "mount-existing-ext4", ResourceID: "part", MountPoint: "/mnt/data"}}, true); err == nil {
					t.Fatal("generic EXT4 mount widened")
				}
			}
		})
	}
}

func TestMBREditorPreparationStopsForBusyChangedOrForgedBindings(t *testing.T) {
	for _, mode := range []string{"busy", "uuid-changed", "scope-forged", "missing-marker", "mount-forged", "raw-unknown"} {
		t.Run(mode, func(t *testing.T) {
			r, p, service, tasks := mbrEditorFixture(t, "vfat", true)
			view, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", RebuildGPT: true}, true)
			if err != nil {
				t.Fatal(err)
			}
			plan := view.Unmount.Plan
			switch mode {
			case "busy":
				p.idleErr = errors.New("PROCESS_BUSY")
			case "uuid-changed":
				r.s.Resources[2].Identity.UUID = "different"
			case "raw-unknown":
				p.probeErr = errors.New("MBR_SIGNATURE_UNKNOWN")
			default:
				var params Parameters
				if err := json.Unmarshal(plan.Request.Parameters, &params); err != nil {
					t.Fatal(err)
				}
				if mode == "missing-marker" {
					params.MBRPreparation = nil
				} else if mode == "scope-forged" {
					params.MBRPreparation.RangeID = "some-range"
				} else {
					params.Operations[0].Kind = "mount-existing-ext4"
				}
				plan.Request.Parameters, _ = json.Marshal(params)
			}
			task, err := service.Apply(context.Background(), plan, "mbr-stop-"+mode, view.Unmount.Confirmation, true, true)
			if err == nil {
				if done(t, tasks, task.ID).State != "failed" {
					t.Fatal("unsafe preparation succeeded")
				}
			}
			if len(p.calls) != 0 || p.fileData == "" || len(r.s.Resources[2].Mounts) != 1 {
				t.Fatal("rejected preparation had effects", p.calls)
			}
		})
	}
}

func TestMBRBindingCannotEnterExt4NativeMount(t *testing.T) {
	binding := writeguard.FilesystemBinding{Filesystem: "vfat"}
	if err := (System{}).MountFilesystem(context.Background(), inventory.Resource{}, "/mnt/unused", binding); err == nil || !strings.Contains(err.Error(), "EXT4_MOUNT_BINDING_REQUIRED") {
		t.Fatal(err)
	}
}
