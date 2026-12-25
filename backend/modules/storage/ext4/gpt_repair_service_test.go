package ext4

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type repairFakeProvider struct {
	*fakeProvider
	file   *os.File
	writes int
}

func (p *repairFakeProvider) InspectGPTRepair(_ context.Context, disk inventory.Resource) (GPTRepairScan, error) {
	size, sector, err := geometry(disk)
	if err != nil {
		return GPTRepairScan{}, err
	}
	health, evidence := readGPTRepairAt(p.file, sector, size)
	scan := GPTRepairScan{Health: health}
	if evidence != nil {
		scan.Before = evidence.beforeImage()
	}
	return scan, nil
}
func (p *repairFakeProvider) RepairGPT(_ context.Context, disk inventory.Resource, expected string) error {
	size, sector, err := geometry(disk)
	if err != nil {
		return err
	}
	if err = writeGPTRelocation(p.file, expected, sector, size); err != nil {
		return err
	}
	p.writes++
	p.reader.mu.Lock()
	p.reader.s.Resources[0].Revision = "disk-repaired"
	p.reader.mu.Unlock()
	return nil
}
func (p *repairFakeProvider) GPT(_ context.Context, disk inventory.Resource) (GPT, error) {
	size, sector, err := geometry(disk)
	if err != nil {
		return GPT{}, err
	}
	return readGPT(p.file, sector, size)
}

func repairFixture(t *testing.T) (*fakeReader, *repairFakeProvider, *Service, *execution.Manager) {
	t.Helper()
	r, base := fixture()
	const size = uint64(256 << 20)
	file, err := os.OpenFile(filepath.Join(t.TempDir(), "repair.img"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	if err = file.Truncate(int64(size)); err != nil {
		t.Fatal(err)
	}
	image := relocationImage()
	for offset, raw := range image.segments {
		if _, err = file.WriteAt(raw, offset); err != nil {
			t.Fatal(err)
		}
	}
	health, _ := readGPTRepairAt(file, 512, size)
	if health.State != "repairable-relocation" {
		t.Fatalf("fixture: %+v", health)
	}
	bytes := strconv.FormatUint(size, 10)
	r.s.Resources[0].Capacity.BlockBytes = &bytes
	r.s.Resources[0].PartitionTable = "gpt"
	r.s.Resources[0].Protected = true
	r.s.Resources[0].Owner = "system"
	r.s.Resources[0].Revision = "disk-gpt-old"
	for _, part := range health.Partitions {
		partSize := strconv.FormatUint((part.Bounds.End-part.Bounds.Start+1)*512, 10)
		r.s.Resources = append(r.s.Resources, inventory.Resource{ID: strconv.Itoa(int(part.Number)), Kind: "partition", Parents: []string{"disk"}, CurrentPath: "/dev/testdiskp" + strconv.Itoa(int(part.Number)), ReadState: inventory.Fresh, Protected: true, Identity: inventory.Identity{Key: "part:" + part.UUID, UUID: part.UUID, Reliable: true}, Revision: "part:" + part.UUID, Capacity: inventory.Capacity{BlockBytes: &partSize}, Extent: ptrExtent(extent(part.Bounds, 512)), Details: map[string]string{"partitionNumber": strconv.Itoa(int(part.Number)), "kernelRangeState": "fresh", "kernelStart512": strconv.FormatUint(part.Bounds.Start, 10), "kernelLength512": strconv.FormatUint(part.Bounds.End-part.Bounds.Start+1, 10)}})
	}
	p := &repairFakeProvider{fakeProvider: base, file: file}
	manager := execution.New(r, t.TempDir())
	return r, p, New(r, manager, p), manager
}

func TestGPTRepairSignedTaskPreservesMountedSystemPartitions(t *testing.T) {
	r, p, service, manager := repairFixture(t)
	r.s.Resources[1].Mounts = []string{"/boot"}
	preview, err := service.PreflightGPTRepair(context.Background(), "disk", true)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Health.State != "repairable-relocation" || len(preview.Backup.TailHeader) != 512 || p.writes != 0 {
		t.Fatalf("preview or premature write: %+v", preview.Health)
	}
	task, err := service.ApplyGPTRepair(context.Background(), preview.Plan, "gpt-repair-test-1", preview.Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, err = manager.Get(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == "succeeded" {
			break
		}
		if task.State == "failed" || task.State == "interrupted" {
			t.Fatalf("task: %s %s", task.State, task.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if task.State != "succeeded" || p.writes != 1 {
		t.Fatalf("task: %s, writes: %d", task.State, p.writes)
	}
	for _, part := range r.Snapshot(context.Background(), true).Resources[1:] {
		if !part.Protected {
			t.Fatal("protected partition changed")
		}
	}
	if health, _ := readGPTRepairAt(p.file, 512, 256<<20); health.State != "healthy" {
		t.Fatalf("after repair: %+v", health)
	}
}

func TestGPTRepairRejectsChangedPlanBeforeWrite(t *testing.T) {
	r, p, service, _ := repairFixture(t)
	preview, err := service.PreflightGPTRepair(context.Background(), "disk", true)
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.s.Resources[0].Revision = "changed"
	r.mu.Unlock()
	if _, err = service.ApplyGPTRepair(context.Background(), preview.Plan, "gpt-repair-test-2", preview.Confirmation, true, true); err == nil || p.writes != 0 {
		t.Fatalf("changed plan accepted: %v, writes %d", err, p.writes)
	}
}

func TestGPTRepairRejectsKernelPartitionMismatch(t *testing.T) {
	r, p, service, _ := repairFixture(t)
	r.mu.Lock()
	r.s.Resources[1].Details["kernelStart512"] = "1024"
	r.mu.Unlock()
	if _, err := service.PreflightGPTRepair(context.Background(), "disk", true); err == nil || p.writes != 0 {
		t.Fatalf("kernel mismatch accepted: %v, writes %d", err, p.writes)
	}
	state, err := service.GPTRepairHealth(context.Background(), "disk", true)
	if err != nil || state.State != "ambiguous" {
		t.Fatalf("health: %+v, %v", state, err)
	}
}
