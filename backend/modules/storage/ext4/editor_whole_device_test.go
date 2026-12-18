package ext4

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type wholeDeviceLayoutProvider struct{ *layoutProvider }

func (p *wholeDeviceLayoutProvider) EmptyTable(ctx context.Context, resource inventory.Resource) (GPT, error) {
	table, err := p.GPT(ctx, resource)
	table.Digest = "empty:" + table.Digest
	return table, err
}

func (p *wholeDeviceLayoutProvider) LegacyTable(ctx context.Context, resource inventory.Resource) (GPT, error) {
	return p.EmptyTable(ctx, resource)
}

type wholeDeviceProbeProvider struct{ blankEditorProvider }

func (p wholeDeviceProbeProvider) LegacyTable(ctx context.Context, resource inventory.Resource) (GPT, error) {
	return p.EmptyTable(ctx, resource)
}

func (p *wholeDeviceLayoutProvider) RunBlock(ctx context.Context, phase, tool string, intent BlockIntent, args ...string) error {
	if err := p.layoutProvider.RunBlock(ctx, phase, tool, intent, args...); err != nil {
		return err
	}
	if tool == "parted" && strings.Contains(strings.Join(args, " "), "mklabel gpt") {
		p.reader.mu.Lock()
		p.reader.s.Resources[0].Filesystem = ""
		delete(p.reader.s.Resources[0].Details, "filesystemUUID")
		filtered := p.reader.s.Resources[:1]
		for _, resource := range p.reader.s.Resources[1:] {
			if resource.Kind != "filesystem" || len(resource.Parents) != 1 || resource.Parents[0] != "disk" {
				filtered = append(filtered, resource)
			}
		}
		p.reader.s.Resources = filtered
		p.reader.mu.Unlock()
		p.freeRanges()
	}
	return nil
}

func wholeDeviceEditorFixture(t *testing.T, mounted bool) (*fakeReader, *fakeProvider, *Service) {
	t.Helper()
	r, provider := fixture()
	r.s.UsageRevision = usageHash()
	disk := &r.s.Resources[0]
	disk.Filesystem = "ext4"
	disk.Details["filesystemUUID"] = "11111111-2222-3333-4444-555555555555"
	filesystem := inventory.Resource{
		ID: "filesystem:whole", Name: "ext4", Kind: "filesystem", CurrentPath: disk.CurrentPath,
		Parents: []string{disk.ID}, Owner: "system", Filesystem: "ext4", ReadState: inventory.Fresh,
		Revision: "whole-ext4-v1", Identity: inventory.Identity{Key: disk.Identity.Key, UUID: disk.Details["filesystemUUID"], Reliable: true},
	}
	if mounted {
		disk.Mounts = []string{"/mnt/legacy"}
		filesystem.Mounts = []string{"/mnt/legacy"}
	}
	r.s.Resources = append(r.s.Resources, filesystem)
	service := New(r, execution.New(r, t.TempDir()), wholeDeviceProbeProvider{blankEditorProvider{&editorProvider{fakeProvider: provider}}})
	service.SetMountNamer(func(context.Context, string) (string, error) { return "/mnt/converted", nil })
	return r, provider, service
}

func TestWholeDeviceFilesystemRequiresExplicitMigrationAndManualUnmount(t *testing.T) {
	r, provider, service := wholeDeviceEditorFixture(t, true)
	if _, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk"}, true); err == nil || !strings.Contains(err.Error(), "WHOLE_DEVICE_FILESYSTEM") {
		t.Fatal("ordinary editor silently admitted a whole-device filesystem", err)
	}
	status, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", LegacyWholeDevice: true}, true)
	if err != nil || status.Ready != nil || status.Unmount == nil || !status.Scope.LegacyWholeDevice {
		t.Fatal(status, err)
	}
	if len(provider.calls) != 0 {
		t.Fatal("inspection wrote to disk", provider.calls)
	}
	r.s.Resources[0].Mounts = nil
	r.s.Resources[1].Mounts = nil
	ready, err := service.InspectEditor(context.Background(), status.Scope, true)
	if err != nil || ready.Ready == nil || ready.Unmount != nil {
		t.Fatal(ready, err)
	}
}

func TestWholeDeviceFilesystemCannotFallBackToBlankProbe(t *testing.T) {
	r, provider, service := wholeDeviceEditorFixture(t, false)
	service.provider = blankEditorProvider{&editorProvider{fakeProvider: provider}}
	if _, err := service.InspectEditor(context.Background(), EditorScope{DiskID: r.s.Resources[0].ID, LegacyWholeDevice: true}, true); err == nil || !strings.Contains(err.Error(), "LEGACY_WHOLE_DEVICE_UNVERIFIED") {
		t.Fatal("whole-device EXT4 was incorrectly treated as a blank disk", err)
	}
}

func TestWholeDeviceFilesystemPlanReleasesLegacyLayoutBeforeCreatingRealPartition(t *testing.T) {
	_, provider, service := wholeDeviceEditorFixture(t, false)
	status, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", LegacyWholeDevice: true}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	drafts := []EditorDraft{
		{ID: "release-legacy", Kind: "release-whole"},
		{ID: "create-one", Kind: "create", StartSector: "8192", Bytes: "33554432", AlignmentMiB: 4, Filesystem: "ext4", NoMount: true},
	}
	preview, err := service.PreflightEditor(context.Background(), *status.Ready, drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Operations) != 2 || preview.Operations[0].Kind != "release-whole" || preview.Operations[0].Original == nil || preview.Operations[0].Original.Kind != "disk" || preview.Operations[0].ExpectedPath != "/dev/testdisk" {
		t.Fatal("legacy layout was not represented explicitly", preview.Operations)
	}
	if preview.Operations[1].Kind != "create" || preview.Operations[1].ExpectedPath != "/dev/testdisk1" || strings.Join(preview.Operations[1].DependsOn, ",") != "release-legacy" {
		t.Fatal("new real partition is not bound after legacy release", preview.Operations)
	}
	if preview.Confirmation != "test-disk" || !preview.InitializeGPT || len(provider.calls) != 0 {
		t.Fatal("destructive conversion was not fully reviewed before writes", preview, provider.calls)
	}
	if _, err = service.PreflightEditor(context.Background(), *status.Ready, drafts[1:], true); err == nil || !strings.Contains(err.Error(), "LEGACY_RELEASE_REQUIRED") {
		t.Fatal("conversion without explicit release was accepted", err)
	}
}

func TestWholeDeviceFilesystemExecutionCreatesGPTThenFormatsOnlyRealPartition(t *testing.T) {
	r, base := fixture()
	r.s.UsageRevision = usageHash()
	disk := &r.s.Resources[0]
	disk.Filesystem = "ext4"
	disk.Details["filesystemUUID"] = "11111111-2222-3333-4444-555555555555"
	r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "filesystem:whole", Name: "ext4", Kind: "filesystem", CurrentPath: disk.CurrentPath, Parents: []string{disk.ID}, Owner: "system", Filesystem: "ext4", ReadState: inventory.Fresh, Revision: "whole-ext4-v1", Identity: inventory.Identity{Key: disk.Identity.Key, UUID: disk.Details["filesystemUUID"], Reliable: true}})
	provider := &wholeDeviceLayoutProvider{&layoutProvider{editorProvider: &editorProvider{fakeProvider: base}}}
	tasks := execution.New(r, t.TempDir())
	service := New(r, tasks, provider)
	service.SetMountNamer(func(_ context.Context, path string) (string, error) {
		return "/mnt/" + strings.TrimPrefix(path, "/dev/"), nil
	})
	status, err := service.InspectEditor(context.Background(), EditorScope{DiskID: "disk", LegacyWholeDevice: true}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	drafts := []EditorDraft{{ID: "release-legacy", Kind: "release-whole"}, {ID: "create-one", Kind: "create", StartSector: "8192", Bytes: "33554432", AlignmentMiB: 4, Filesystem: "ext4", NoMount: true}}
	preview, err := service.PreflightEditor(context.Background(), *status.Ready, drafts, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.ApplyEditor(context.Background(), preview.Plan, "whole-device-conversion", preview.Confirmation, true, true, "")
	if err != nil {
		t.Fatal(err)
	}
	result := done(t, tasks, task.ID)
	if result.State != "succeeded" {
		t.Fatal(result, provider.calls)
	}
	joined := strings.Join(provider.calls, "\n")
	policy, label, create, format := strings.Index(joined, "policy false"), strings.Index(joined, "mklabel gpt"), strings.Index(joined, "mkpart"), strings.Index(joined, "mkfs.ext4")
	if policy < 0 || label <= policy || create <= label || format <= create || strings.Contains(joined, "mkfs.ext4 "+fmt.Sprint(disk.CurrentPath)+"\n") || !strings.Contains(joined, "/dev/testdisk1") {
		t.Fatal("unsafe conversion order or whole-disk format", provider.calls)
	}
}

func TestMDLegacyFilesystemConvertsToRealMDPartition(t *testing.T) {
	r, provider, service := wholeDeviceEditorFixture(t, false)
	array := &r.s.Resources[0]
	array.Kind = "md"
	array.CurrentPath = "/dev/md1"
	array.Identity.Key, array.Identity.UUID = "md:array-uuid", "array-uuid"
	array.Details["mdActivityState"] = "fresh"
	array.Details["mdDegraded"] = "0"
	array.Details["mdArrayState"] = "clean"
	array.Details["mdSyncAction"] = "idle"
	r.s.Resources[1].CurrentPath = array.CurrentPath
	status, err := service.InspectEditor(context.Background(), EditorScope{DiskID: array.ID, LegacyWholeDevice: true}, true)
	if err != nil || status.Ready == nil {
		t.Fatal(status, err)
	}
	preview, err := service.PreflightEditor(context.Background(), *status.Ready, []EditorDraft{
		{ID: "release", Kind: "release-whole"},
		{ID: "create", Kind: "create", StartSector: "8192", Bytes: "33554432", AlignmentMiB: 4, Filesystem: "ext4", NoMount: true},
	}, true)
	if err != nil || len(preview.Operations) != 2 || preview.Operations[1].ExpectedPath != "/dev/md1p1" || len(provider.calls) != 0 {
		t.Fatal(preview, err, provider.calls)
	}
	array.Details["mdDegraded"] = "1"
	if _, err := service.InspectEditor(context.Background(), EditorScope{DiskID: array.ID, LegacyWholeDevice: true}, true); err == nil || !strings.Contains(err.Error(), "MD_DEGRADED") {
		t.Fatal("degraded array admitted", err)
	}
}
