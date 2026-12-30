package writeflow

import (
	"context"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/raid/inventory"
	"github.com/istoreos/quickstart/backend/modules/raid/writecommands"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"reflect"
	"strings"
	"testing"
)

type fakeStore struct {
	disks     map[string]*Disk
	partPaths map[string]string

	freeMd int

	readErr       error
	unmountErr    error
	eraseErr      error
	makePartErr   error
	runCreateErr  error
	initGPTErr    error
	runDeleteErr  error
	runAddErr     error
	runRemoveErr  error
	runRecoverErr error
	genConfigErr  error
	uuidErr       error
	removedUUID   string
	growErr       error
	countErr      error
	rawUnmountErr error
	addStderr     string
	activeDevices uint64

	events []string
}

func TestCreatePreflightsAllMembersBeforeWrites(t *testing.T) {
	for _, tc := range []struct {
		level string
		paths []string
		disks map[string]*Disk
	}{
		{"raid1", []string{"/dev/sda", "/dev/sdb"}, map[string]*Disk{"sda": {Path: "/dev/sda"}}},
		{"raid1", []string{"/dev/sda", "/dev/sda"}, map[string]*Disk{"sda": {Path: "/dev/sda"}}},
		{"unsupported", []string{"/dev/sda", "/dev/sdb"}, nil},
		{"raid6", []string{"/dev/sda", "/dev/sdb", "/dev/sdc"}, nil},
		{"raid1", []string{"/dev/sda", "/dev/sdb"}, map[string]*Disk{"sda": {Path: "/dev/sda"}, "sdb": {Path: "/dev/sdb", Partitions: []Partition{{MountPoint: "Raid Member: md0"}}}}},
	} {
		store := &fakeStore{disks: tc.disks}
		if _, err := NewService(store).Create(context.Background(), CreateInput{Level: tc.level, DevicePaths: tc.paths}); err == nil {
			t.Fatal("invalid create accepted")
		}
		for _, event := range store.events {
			if !strings.HasPrefix(event, "read:") {
				t.Fatalf("preflight failure caused side effect: %s", event)
			}
		}
	}
}

func (store *fakeStore) ReadDisk(ctx context.Context, name string) (*Disk, error) {
	store.events = append(store.events, "read:"+name)
	if store.readErr != nil {
		return nil, store.readErr
	}
	return store.disks[name], nil
}

func (store *fakeStore) Unmount(ctx context.Context, mountPoint string) error {
	store.events = append(store.events, "unmount:"+mountPoint)
	return store.unmountErr
}

func (store *fakeStore) Erase(ctx context.Context, path string) error {
	store.events = append(store.events, "erase:"+path)
	return store.eraseErr
}

func (store *fakeStore) MakeRaidPart(ctx context.Context, path string) (string, error) {
	store.events = append(store.events, "make-part:"+path)
	if resolved := store.partPaths[path]; resolved != "" {
		return resolved, store.makePartErr
	}
	return inventory.DiskToPart(path, "1"), store.makePartErr
}

func (store *fakeStore) WaitAfterPartition(ctx context.Context) {
	store.events = append(store.events, "wait-partition")
}

func (store *fakeStore) WaitAfterCreate(ctx context.Context) {
	store.events = append(store.events, "wait-create")
}

func (store *fakeStore) CheckCreateDestination(context.Context, string) error { return nil }

func (store *fakeStore) FindFreeMd(min int) int {
	store.events = append(store.events, "find-md")
	return store.freeMd
}

func (store *fakeStore) RunCreate(ctx context.Context, path, level string, members []string) error {
	command := writecommands.BuildCreateCommand(path, level, members)
	store.events = append(store.events, "create:"+command)
	return store.runCreateErr
}

func (store *fakeStore) InitializeNewArrayGPT(ctx context.Context, path string) error {
	store.events = append(store.events, "init-gpt:"+path)
	return store.initGPTErr
}

func (store *fakeStore) GenerateMdadmConfig(ctx context.Context, removedUUID string) error {
	store.removedUUID = removedUUID
	store.events = append(store.events, "gen-config")
	return store.genConfigErr
}

func (store *fakeStore) ArrayUUID(ctx context.Context, path string) (string, error) {
	store.events = append(store.events, "array-uuid:"+path)
	return "11111111:22222222:33333333:44444444", store.uuidErr
}

func (store *fakeStore) UnmountMountPath(ctx context.Context, mountPath string) error {
	store.events = append(store.events, "raw-unmount:"+mountPath)
	return store.rawUnmountErr
}

func (store *fakeStore) RunDelete(ctx context.Context, path string, members []string) error {
	commands := writecommands.BuildDeleteCommands(path, members)
	store.events = append(store.events, "delete:"+fmt.Sprint(commands))
	return store.runDeleteErr
}

func (store *fakeStore) RemoveDeletedDevice(ctx context.Context, path string) {
	store.events = append(store.events, "remove:"+path)
}

func (store *fakeStore) ActiveDeviceCount(ctx context.Context, path string) (uint64, error) {
	store.events = append(store.events, "active-count:"+path)
	return store.activeDevices, store.countErr
}

func (store *fakeStore) RunAdd(ctx context.Context, path, member string) (string, error) {
	command := writecommands.BuildAddCommand(path, member)
	store.events = append(store.events, "add:"+command)
	return store.addStderr, store.runAddErr
}

func (store *fakeStore) Grow(ctx context.Context, path string, count uint64) error {
	command := writecommands.BuildGrowCommand(path, count)
	store.events = append(store.events, "grow:"+command)
	return store.growErr
}

func (store *fakeStore) RunRemove(ctx context.Context, path, member string) error {
	commands := writecommands.BuildRemoveCommands(path, member)
	store.events = append(store.events, "remove-member:"+fmt.Sprint(commands))
	return store.runRemoveErr
}

func (store *fakeStore) RunRecover(ctx context.Context, path, member string) error {
	commands := writecommands.BuildRecoverCommands(path, member)
	store.events = append(store.events, "recover:"+fmt.Sprint(commands))
	return store.runRecoverErr
}

func TestCreatePreparesDisksCreatesArrayAndGeneratesConfig(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		freeMd: 1,
		disks: map[string]*Disk{
			"sda": {Path: "/dev/sda", Partitions: []Partition{{MountPoint: "/mnt/a"}}},
			"sdb": {Path: "/dev/sdb"},
		},
	}

	got, err := NewService(store).Create(context.Background(), CreateInput{
		Level:       "raid1",
		DevicePaths: []string{"/dev/sda", "/dev/sdb"},
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if got != "/dev/md1" {
		t.Fatalf("unexpected created device: %q", got)
	}

	want := []string{
		"read:sda",
		"read:sdb",
		"find-md",
		"unmount:/mnt/a",
		"erase:/dev/sda",
		"make-part:/dev/sda",
		"erase:/dev/sdb",
		"make-part:/dev/sdb",
		"wait-partition",
		"create:mdadm -C /dev/md1 --run --quiet --homehost=any -n 2 -l 1 /dev/sda1 /dev/sdb1",
		"gen-config",
		"init-gpt:/dev/md1",
		"wait-create",
	}
	if !reflect.DeepEqual(store.events, want) {
		t.Fatalf("unexpected events:\nwant=%#v\ngot=%#v", want, store.events)
	}
}

func TestCreateReportsPartialFailureWhenNewArrayGPTCannotBeInitialized(t *testing.T) {
	store := &fakeStore{
		freeMd:     1,
		initGPTErr: errors.New("write failed"),
		disks: map[string]*Disk{
			"sda": {Path: "/dev/sda"},
			"sdb": {Path: "/dev/sdb"},
		},
	}
	_, err := NewService(store).Create(context.Background(), CreateInput{Level: "raid1", DevicePaths: []string{"/dev/sda", "/dev/sdb"}})
	if err == nil || !strings.Contains(err.Error(), "PARTIAL_RAID_CREATE") {
		t.Fatalf("expected partial failure, got %v", err)
	}
	if !reflect.DeepEqual(store.events[len(store.events)-2:], []string{"gen-config", "init-gpt:/dev/md1"}) {
		t.Fatalf("created array config must be saved before GPT failure: %#v", store.events)
	}
}

func TestCreateRejectsInsufficientMembers(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	_, err := NewService(store).Create(context.Background(), CreateInput{
		Level:       "raid5",
		DevicePaths: []string{"/dev/sda", "/dev/sdb"},
	})
	if err == nil || err.Error() != "没有足够的成员设备" {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(store.events) != 0 {
		t.Fatalf("did not expect store calls, got %#v", store.events)
	}
}

func TestCreateDoesNotEraseWhenNoArraySlotOrLaterUnmountFails(t *testing.T) {
	for _, tc := range []struct {
		free       int
		unmountErr error
	}{{-1, nil}, {0, errors.New("busy filesystem")}} {
		store := &fakeStore{freeMd: tc.free, unmountErr: tc.unmountErr, disks: map[string]*Disk{
			"sda": {Path: "/dev/sda"},
			"sdb": {Path: "/dev/sdb", Partitions: []Partition{{Path: "/dev/sdb1", MountPoint: "/mnt/busy"}}},
		}}
		if _, err := NewService(store).Create(context.Background(), CreateInput{Level: "raid1", DevicePaths: []string{"/dev/sda", "/dev/sdb"}}); err == nil {
			t.Fatal("expected pre-write failure")
		}
		for _, event := range store.events {
			if strings.HasPrefix(event, "erase:") || strings.HasPrefix(event, "make-part:") {
				t.Fatalf("pre-write failure erased disk: %s", event)
			}
		}
	}
}

func TestCreateRejectsExistingRaidMember(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		disks: map[string]*Disk{
			"sda": {Path: "/dev/sda", Partitions: []Partition{{MountPoint: "Raid Member: md1"}}},
			"sdb": {Path: "/dev/sdb"},
		},
	}

	_, err := NewService(store).Create(context.Background(), CreateInput{
		Level:       "raid1",
		DevicePaths: []string{"/dev/sda", "/dev/sdb"},
	})
	if err == nil || err.Error() != "Raid Member: md1 already found" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreateFailurePreservesCauseAndDoesNotGuessCleanupOrRetry(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		freeMd:       2,
		runCreateErr: errors.New("failed"),
		disks: map[string]*Disk{
			"sda": {Path: "/dev/sda"},
			"sdb": {Path: "/dev/sdb"},
		},
	}

	_, err := NewService(store).Create(context.Background(), CreateInput{
		Level:       "raid1",
		DevicePaths: []string{"/dev/sda", "/dev/sdb"},
	})
	if !errors.Is(err, store.runCreateErr) || !strings.Contains(err.Error(), "不要重复清盘") {
		t.Fatal(err)
	}
	if last := store.events[len(store.events)-1]; !strings.HasPrefix(last, "create:") {
		t.Fatal("failure executed unverified cleanup", store.events)
	}
}

func TestDeleteUnmountsStopsRemovesAndRegeneratesConfig(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}

	if err := NewService(store).Delete(context.Background(), DeleteInput{
		Path:      "/dev/md1",
		MountPath: "/mnt/raid",
		Members:   []string{"/dev/sda1", "/dev/sdb1"},
	}); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}

	want := []string{
		"array-uuid:/dev/md1",
		"raw-unmount:/mnt/raid",
		"delete:[mdadm --stop /dev/md1 mdadm --remove /dev/md1 mdadm --zero-superblock /dev/sda1 /dev/sdb1]",
		"remove:/dev/md1",
		"gen-config",
	}
	if !reflect.DeepEqual(store.events, want) {
		t.Fatalf("unexpected delete events:\nwant=%#v\ngot=%#v", want, store.events)
	}
}

func TestDeleteWrapsUnmountAndDeleteErrors(t *testing.T) {
	t.Parallel()

	unmountStore := &fakeStore{rawUnmountErr: errors.New("busy")}
	err := NewService(unmountStore).Delete(context.Background(), DeleteInput{MountPath: "/mnt/raid"})
	if err == nil || err.Error() != "卸载磁盘失败busy" {
		t.Fatalf("unexpected unmount error: %v", err)
	}

	deleteStore := &fakeStore{runDeleteErr: errors.New("failed")}
	err = NewService(deleteStore).Delete(context.Background(), DeleteInput{Path: "/dev/md1"})
	if err == nil || err.Error() != "raid删除失败failed" {
		t.Fatalf("unexpected delete error: %v", err)
	}
}

func TestAddPreparesMemberAddsAndGrowsArray(t *testing.T) {
	t.Parallel()

	store := &fakeStore{activeDevices: 2}

	if err := NewService(store).Add(context.Background(), MemberInput{
		Path:       "/dev/md1",
		MemberPath: "/dev/sdc",
	}); err != nil {
		t.Fatalf("Add returned error: %v", err)
	}

	want := []string{
		"active-count:/dev/md1",
		"erase:/dev/sdc",
		"make-part:/dev/sdc",
		"wait-partition",
		"add:mdadm -a /dev/md1 /dev/sdc1",
		"grow:mdadm -G /dev/md1 -n 3",
	}
	if !reflect.DeepEqual(store.events, want) {
		t.Fatalf("unexpected add events:\nwant=%#v\ngot=%#v", want, store.events)
	}
}

func TestAddWrapsAddErrorWithStderr(t *testing.T) {
	t.Parallel()

	store := &fakeStore{activeDevices: 2, runAddErr: errors.New("failed"), addStderr: "stderr"}
	err := NewService(store).Add(context.Background(), MemberInput{Path: "/dev/md1", MemberPath: "/dev/sdc"})
	if err == nil || err.Error() != "扩充成员失败 stderr" {
		t.Fatalf("unexpected add error: %v", err)
	}
}

func TestRemoveRunsFailAndRemoveCommands(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}

	if err := NewService(store).Remove(context.Background(), MemberInput{
		Path:       "/dev/md1",
		MemberPath: "/dev/sdc1",
	}); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}

	want := []string{"remove-member:[mdadm --manage /dev/md1 --fail /dev/sdc1 mdadm --manage /dev/md1 --remove /dev/sdc1]"}
	if !reflect.DeepEqual(store.events, want) {
		t.Fatalf("unexpected remove events:\nwant=%#v\ngot=%#v", want, store.events)
	}
}

func TestRemoveWrapsError(t *testing.T) {
	t.Parallel()

	store := &fakeStore{runRemoveErr: errors.New("failed")}
	err := NewService(store).Remove(context.Background(), MemberInput{Path: "/dev/md1", MemberPath: "/dev/sdc1"})
	if !errors.Is(err, store.runRemoveErr) || !strings.Contains(err.Error(), "当前成员状态") {
		t.Fatalf("unexpected remove error: %v", err)
	}
}

func TestRecoverUsesExistingRaidPartitionWhenRequested(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		disks: map[string]*Disk{
			"sdc": {Path: "/dev/sdc", Partitions: []Partition{{Path: "/dev/sdc1", IsRaidOn: true}}},
		},
	}

	if err := NewService(store).Recover(context.Background(), RecoverInput{
		Path:               "/dev/md1",
		MemberPath:         "sdc",
		CheckRaidPartition: true,
	}); err != nil {
		t.Fatalf("Recover returned error: %v", err)
	}

	want := []string{
		"read:sdc",
		"wait-partition",
		"recover:[mdadm -a /dev/md1 /dev/sdc1]",
	}
	if !reflect.DeepEqual(store.events, want) {
		t.Fatalf("unexpected recover events:\nwant=%#v\ngot=%#v", want, store.events)
	}
}

func TestRecoverPreparesMemberWhenExistingRaidPartitionIsNotUsed(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}

	if err := NewService(store).Recover(context.Background(), RecoverInput{
		Path:       "/dev/md1",
		MemberPath: "/dev/sdc",
	}); err != nil {
		t.Fatalf("Recover returned error: %v", err)
	}

	want := []string{
		"erase:/dev/sdc",
		"make-part:/dev/sdc",
		"wait-partition",
		"recover:[mdadm -a /dev/md1 /dev/sdc1]",
	}
	if !reflect.DeepEqual(store.events, want) {
		t.Fatalf("unexpected recover events:\nwant=%#v\ngot=%#v", want, store.events)
	}
}

func TestRecoverPreservesCauseAndRequestsStateVerification(t *testing.T) {
	t.Parallel()

	store := &fakeStore{runRecoverErr: errors.New("failed")}
	err := NewService(store).Recover(context.Background(), RecoverInput{Path: "/dev/md1", MemberPath: "/dev/sdc"})
	if !errors.Is(err, store.runRecoverErr) || !strings.Contains(err.Error(), "核对当前成员状态") {
		t.Fatal(err)
	}
}

func TestConfirmedExistingRecoveryNeverFallsBackToErase(t *testing.T) {
	ctx := lease.WithExistingRaidMember(context.Background(), "/dev/sdc")
	for _, valid := range []bool{false, true} {
		store := &fakeStore{disks: map[string]*Disk{"/dev/sdc": {Path: "/dev/sdc", Partitions: []Partition{{Path: "/dev/sdc1", IsRaidOn: valid}}}}}
		err := NewService(store).Recover(ctx, RecoverInput{Path: "/dev/md0", MemberPath: "/dev/sdc", CheckRaidPartition: true})
		if (err == nil) != valid {
			t.Fatal(valid, err)
		}
		for _, event := range store.events {
			if strings.HasPrefix(event, "erase:") {
				t.Fatal("unconfirmed destructive fallback", store.events)
			}
		}
	}
}

func TestNewMembersUseResolvedPartitionWithoutConstructingDeviceNames(t *testing.T) {
	for _, action := range []string{"create", "add", "recover"} {
		store := &fakeStore{freeMd: 2, activeDevices: 2, disks: map[string]*Disk{"sda": {Path: "/dev/sda"}, "sdb": {Path: "/dev/sdb"}}, partPaths: map[string]string{"/dev/sda": "/dev/actual-a", "/dev/sdb": "/dev/actual-b"}}
		var err error
		switch action {
		case "create":
			_, err = NewService(store).Create(context.Background(), CreateInput{Level: "raid1", DevicePaths: []string{"/dev/sda", "/dev/sdb"}})
		case "add":
			err = NewService(store).Add(context.Background(), MemberInput{Path: "/dev/md2", MemberPath: "/dev/sda"})
		case "recover":
			err = NewService(store).Recover(context.Background(), RecoverInput{Path: "/dev/md2", MemberPath: "/dev/sda"})
		}
		if err != nil {
			t.Fatal(action, err)
		}
		joined := strings.Join(store.events, "\n")
		if !strings.Contains(joined, "/dev/actual-a") || strings.Contains(joined, "/dev/sda1") {
			t.Fatal(action, store.events)
		}
	}
}

func TestGrowFailureReportsPartialAddAndNeverRepeatsErase(t *testing.T) {
	cause := errors.New("injected grow failure")
	store := &fakeStore{activeDevices: 2, growErr: cause}
	err := NewService(store).Add(context.Background(), MemberInput{Path: "/dev/md1", MemberPath: "/dev/sdc"})
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "PARTIAL_RAID_ADD") {
		t.Fatal(err)
	}
	erases := 0
	for _, event := range store.events {
		if event == "erase:/dev/sdc" {
			erases++
		}
	}
	if erases != 1 || !strings.HasPrefix(store.events[len(store.events)-1], "grow:") {
		t.Fatal(store.events)
	}
}
func TestUnverifiedActiveCountStopsBeforeMemberPreparation(t *testing.T) {
	for _, cause := range []error{nil, errors.New("detail failed")} {
		store := &fakeStore{countErr: cause}
		err := NewService(store).Add(context.Background(), MemberInput{Path: "/dev/md1", MemberPath: "/dev/sdc"})
		if err == nil || len(store.events) != 1 || store.events[0] != "active-count:/dev/md1" {
			t.Fatal(err, store.events)
		}
	}
}

func TestDeleteRemovesOnlyTheUUIDVerifiedBeforeStopping(t *testing.T) {
	store := &fakeStore{}
	if err := NewService(store).Delete(context.Background(), DeleteInput{Path: "/dev/md1", Members: []string{"/dev/sdb1"}}); err != nil {
		t.Fatal(err)
	}
	if store.removedUUID != "11111111:22222222:33333333:44444444" {
		t.Fatal(store.removedUUID)
	}
	failed := &fakeStore{uuidErr: errors.New("UUID lookup failed")}
	if err := NewService(failed).Delete(context.Background(), DeleteInput{Path: "/dev/md1"}); err == nil || len(failed.events) != 1 {
		t.Fatal(err, failed.events)
	}
}
