package ext4

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type unknownInitializeFakeProvider struct {
	*fakeProvider
	writes int
}

func (*unknownInitializeFakeProvider) ProbeUnknownMetadata(context.Context, inventory.Resource) (string, error) {
	return strings.Repeat("a", 64), nil
}
func (*unknownInitializeFakeProvider) CheckIdle(context.Context, []inventory.Resource, bool) error {
	return nil
}
func (*unknownInitializeFakeProvider) BeginEditor(ctx context.Context, _ string) (context.Context, func() error, error) {
	return ctx, func() error { return nil }, nil
}
func (p *unknownInitializeFakeProvider) RunBlock(_ context.Context, _, tool string, intent BlockIntent, args ...string) error {
	if tool != "parted" || intent.Request.Action != "unknown-initialize-gpt" || intent.UnknownDigest != strings.Repeat("a", 64) || len(args) != 4 || args[2] != "mklabel" || args[3] != "gpt" {
		return errors.New("unexpected device write")
	}
	p.reader.mu.Lock()
	p.reader.s.Resources[0].PartitionTable = "gpt"
	p.reader.s.Resources[0].Revision = "device-gpt"
	p.reader.mu.Unlock()
	p.writes++
	return nil
}
func (*unknownInitializeFakeProvider) GPT(context.Context, inventory.Resource) (GPT, error) {
	return emptyGPT(134217728, 512, "new-gpt"), nil
}

func unknownInitializeServiceFixture(t *testing.T) (*fakeReader, *unknownInitializeFakeProvider, *Service, *execution.Manager) {
	t.Helper()
	r, base := fixture()
	device := &r.s.Resources[0]
	device.Kind, device.Name, device.CurrentPath = "md", "md1", "/dev/md1"
	device.Identity.UUID = "device-uuid"
	device.Details["mdActivityState"] = "fresh"
	device.Details["mdDegraded"] = "0"
	device.Details["mdSyncAction"] = "idle"
	device.Details["mdArrayState"] = "clean"
	r.s.UsageRevision = inventory.UsageRevision(r.s.UsageFacts)
	p := &unknownInitializeFakeProvider{fakeProvider: base}
	manager := execution.New(r, t.TempDir())
	return r, p, New(r, manager, p), manager
}

func TestUnknownInitializeRequiresTypedReviewAndCompletesSignedTask(t *testing.T) {
	_, provider, service, manager := unknownInitializeServiceFixture(t)
	preview, err := service.PreflightUnknownInitialize(context.Background(), "disk", true)
	if err != nil || preview.Confirmation != "md1" || provider.writes != 0 {
		t.Fatalf("preview: %v %+v", err, preview)
	}
	if _, err = service.ApplyUnknownInitialize(context.Background(), preview.Plan, "md-gpt-wrong-confirmation", "other", true, true); err == nil || provider.writes != 0 {
		t.Fatalf("wrong device name admitted: %v", err)
	}
	task, err := service.ApplyUnknownInitialize(context.Background(), preview.Plan, "md-gpt-signed-task", "md1", true, true)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, err = manager.Get(task.ID)
		if err != nil || task.State == "failed" || task.State == "interrupted" {
			t.Fatalf("task: %+v %v", task, err)
		}
		if task.State == "succeeded" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if task.State != "succeeded" || provider.writes != 1 {
		t.Fatalf("task: %+v; writes=%d", task, provider.writes)
	}
}

func TestUnknownInitializeRejectsChangedDeviceBeforeWriting(t *testing.T) {
	r, provider, service, _ := unknownInitializeServiceFixture(t)
	preview, err := service.PreflightUnknownInitialize(context.Background(), "disk", true)
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.s.Resources[0].Revision = "changed"
	r.mu.Unlock()
	if _, err = service.ApplyUnknownInitialize(context.Background(), preview.Plan, "md-gpt-stale", "md1", true, true); err == nil || provider.writes != 0 {
		t.Fatalf("changed device admitted: %v", err)
	}
}

func TestUnknownInitializePhysicalDiskRequiresSignedTypedReview(t *testing.T) {
	r, provider, service, manager := unknownInitializeServiceFixture(t)
	r.s.Resources[0].Kind = "disk"
	r.s.Resources[0].Name = "sdd"
	r.s.Resources[0].CurrentPath = "/dev/sdd"
	r.s.Resources[0].Identity.UUID = ""
	preview, err := service.PreflightUnknownInitialize(context.Background(), "disk", true)
	if err != nil || preview.Device.Kind != "disk" || preview.Confirmation != "sdd" || provider.writes != 0 {
		t.Fatalf("physical disk preview: %v %+v", err, preview)
	}
	if _, err = service.ApplyUnknownInitialize(context.Background(), preview.Plan, "disk-wrong-name", "md1", true, true); err == nil || provider.writes != 0 {
		t.Fatalf("wrong disk name admitted: %v", err)
	}
	task, err := service.ApplyUnknownInitialize(context.Background(), preview.Plan, "disk-signed-task", "sdd", true, true)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, err = manager.Get(task.ID)
		if err != nil || task.State == "failed" || task.State == "interrupted" {
			t.Fatalf("disk task: %+v %v", task, err)
		}
		if task.State == "succeeded" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if task.State != "succeeded" || provider.writes != 1 {
		t.Fatalf("disk task: %+v; writes=%d", task, provider.writes)
	}
}
