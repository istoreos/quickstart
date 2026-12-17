package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/istoreos/quickstart/backend/models"
	disklifecycle "github.com/istoreos/quickstart/backend/modules/nas/disklifecycle"
	"github.com/istoreos/quickstart/backend/utils"
)

type NasDiskSnapshotReader = disklifecycle.SnapshotReader
type NasDiskCommandStore = disklifecycle.CommandStore
type NasDiskMountPointGenerator = disklifecycle.MountPointGenerator

var readNasAllDisks = func(ctx context.Context) ([]*models.NasDiskInfo, error) {
	return getAllDisks(ctx)
}

var readNasDisk = func(name string) (*models.NasDiskInfo, error) {
	return get_disk_info(name)
}

var readNasDiskIncludeFree = func(name string) (*models.NasDiskInfo, error) {
	return get_disk_info_include_free(name)
}

type defaultNasDiskSnapshotReader struct{}

func newDefaultNasDiskSnapshotReader() NasDiskSnapshotReader {
	return &defaultNasDiskSnapshotReader{}
}

func (reader *defaultNasDiskSnapshotReader) ReadAll(ctx context.Context) ([]NasDiskLifecycleDiskSnapshot, error) {
	disks, err := readNasAllDisks(ctx)
	if err != nil {
		return nil, err
	}
	return buildNasDiskLifecycleDiskSnapshots(disks), nil
}

func (reader *defaultNasDiskSnapshotReader) ReadDisk(ctx context.Context, name string) (*NasDiskLifecycleDiskSnapshot, error) {
	disk, err := readNasDisk(name)
	if err != nil {
		return nil, err
	}
	snapshots := buildNasDiskLifecycleDiskSnapshots([]*models.NasDiskInfo{disk})
	if len(snapshots) == 0 {
		return nil, nil
	}
	return &snapshots[0], nil
}

func (reader *defaultNasDiskSnapshotReader) ReadDiskIncludeFree(ctx context.Context, name string) (*NasDiskLifecycleDiskSnapshot, error) {
	disk, err := readNasDiskIncludeFree(name)
	if err != nil {
		return nil, err
	}
	snapshots := buildNasDiskLifecycleDiskSnapshots([]*models.NasDiskInfo{disk})
	if len(snapshots) == 0 {
		return nil, nil
	}
	return &snapshots[0], nil
}

type defaultNasDiskCommandStore struct{ ctx context.Context }

func (store *defaultNasDiskCommandStore) WithContext(ctx context.Context) NasDiskCommandStore {
	return &defaultNasDiskCommandStore{ctx: ctx}
}
func (store *defaultNasDiskCommandStore) context() context.Context {
	if store.ctx != nil {
		return store.ctx
	}
	return context.Background()
}

func newDefaultNasDiskCommandStore() NasDiskCommandStore {
	return &defaultNasDiskCommandStore{}
}

func (store *defaultNasDiskCommandStore) Mount(devicePath string, mountPoint string) error {
	return newNasDiskCommandService().Mount(store.context(), devicePath, mountPoint)
}

func (store *defaultNasDiskCommandStore) UnMount(devicePath string) error {
	return newNasDiskCommandService().UnMount(store.context(), devicePath)
}

func (store *defaultNasDiskCommandStore) Unmount(mountPoint string) error {
	return newNasDiskCommandService().Unmount(store.context(), mountPoint)
}

func (store *defaultNasDiskCommandStore) Erase(devicePath string) error {
	return newNasDiskCommandService().Erase(store.context(), devicePath)
}

func (store *defaultNasDiskCommandStore) MakePart(devicePath string) error {
	return newNasDiskCommandService().MakePart(store.context(), devicePath)
}

func (store *defaultNasDiskCommandStore) FixGPTTable(devicePath string) error {
	cmdStr := fmt.Sprintf(`printf "ok\nfix\n" | parted ---pretend-input-tty %v print`, utils.ShellQuote(devicePath))
	err := utils.StorageRun(store.context(), []string{cmdStr}, 0)
	if err != nil {
		return errors.New("fix gpt table 报错" + cmdStr)
	}
	return nil
}

func (store *defaultNasDiskCommandStore) MakePartRange(devicePath string, typeOrName string, alignedStart uint64, alignedEnd uint64) error {
	cmdStr := fmt.Sprintf("parted -a optimal %v mkpart %v ext4 %vs %vs", utils.ShellQuote(devicePath), utils.ShellQuote(typeOrName), alignedStart, alignedEnd)
	stdout, stderr, err := utils.StorageOutErr(store.context(), []string{cmdStr}, 0)
	if err != nil {
		return errors.New(stderr + stdout + "创建分区失败 " + cmdStr)
	}
	return nil
}

func (store *defaultNasDiskCommandStore) Ext4Partition(devicePath string) error {
	return newNasDiskCommandService().Ext4Partition(store.context(), devicePath)
}

func (store *defaultNasDiskCommandStore) AddFstab(uuid string, path string, skipExisted bool) (string, error) {
	return newNasDiskCommandService().AddFstab(store.context(), uuid, path, skipExisted, loadFstabMounts())
}

func (store *defaultNasDiskCommandStore) CommitFstab() error {
	return newNasDiskCommandService().CommitFstab(store.context())
}

func (store *defaultNasDiskCommandStore) CommitFstabAndBlockMount() error {
	return newNasDiskCommandService().CommitFstabAndBlockMount(store.context())
}

type defaultNasDiskMountPointGenerator struct{}

func newDefaultNasDiskMountPointGenerator() NasDiskMountPointGenerator {
	return &defaultNasDiskMountPointGenerator{}
}

func (generator *defaultNasDiskMountPointGenerator) Generate(name string) string {
	return genMountPoint(name)
}
