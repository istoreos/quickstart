package service

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/raid/writeflow"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
)

type raidWriteFlowStore struct {
	session *raidexec.Session
}

func newRaidWriteFlowService(session *raidexec.Session) *writeflow.Service {
	return writeflow.NewService(&raidWriteFlowStore{session: session})
}
func (store raidWriteFlowStore) ReadDisk(ctx context.Context, name string) (*writeflow.Disk, error) {
	snapshot, err := store.session.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	path := name
	if !strings.HasPrefix(path, "/dev/") {
		path = "/dev/" + name
	}
	for _, r := range snapshot.Resources {
		if r.Kind != "disk" || r.CurrentPath != path {
			continue
		}
		disk := &writeflow.Disk{Path: path, Partitions: []writeflow.Partition{}}
		for _, part := range snapshot.Resources {
			if part.Kind != "partition" || len(part.Parents) != 1 || part.Parents[0] != r.ID {
				continue
			}
			mount := ""
			if len(part.Mounts) > 0 {
				mount = part.Mounts[0]
			}
			disk.Partitions = append(disk.Partitions, writeflow.Partition{Path: part.CurrentPath, MountPoint: mount, IsRaidOn: part.Filesystem == "linux_raid_member"})
		}
		return disk, nil
	}
	return nil, errors.New("RAID_DISK_NOT_FOUND")
}
func (store raidWriteFlowStore) Unmount(ctx context.Context, target string) error {
	return store.session.Unmount(ctx, target)
}
func (store raidWriteFlowStore) Erase(ctx context.Context, path string) error {
	return store.session.Erase(ctx, path)
}
func (store raidWriteFlowStore) MakeRaidPart(ctx context.Context, path string) (string, error) {
	return store.session.MakeRaidPart(ctx, path)
}

// The session already waits for and verifies actual kernel transitions.
func (store raidWriteFlowStore) WaitAfterPartition(context.Context) {}
func (store raidWriteFlowStore) WaitAfterCreate(context.Context)    {}
func (store raidWriteFlowStore) FindFreeMd(min int) int {
	return (raidMdadmConfigStore{}).FindFreeMd(min)
}
func (store raidWriteFlowStore) RunCreate(ctx context.Context, path, level string, members []string) error {
	return store.session.CreateArray(ctx, path, level, members)
}
func (store raidWriteFlowStore) InitializeNewArrayGPT(ctx context.Context, path string) error {
	return store.session.InitializeNewArrayGPT(ctx, path)
}
func (store raidWriteFlowStore) GenerateMdadmConfig(ctx context.Context, removedUUID string) error {
	if _, err := store.session.Snapshot(ctx); err != nil {
		return err
	}
	return newRaidMdadmConfigService().Generate(ctx, removedUUID)
}
func (store raidWriteFlowStore) ArrayUUID(ctx context.Context, path string) (string, error) {
	return store.session.ArrayUUID(ctx, path)
}
func (store raidWriteFlowStore) UnmountMountPath(ctx context.Context, target string) error {
	return store.session.Unmount(ctx, target)
}
func (store raidWriteFlowStore) RunDelete(ctx context.Context, path string, members []string) error {
	return store.session.Delete(ctx, path, members)
}

// The verified stop lets the kernel/udev retire its node. Never unlink a public
// path that may have been reused by another block instance.
func (store raidWriteFlowStore) RemoveDeletedDevice(context.Context, string) {}
func (store raidWriteFlowStore) ActiveDeviceCount(ctx context.Context, path string) (uint64, error) {
	return store.session.ActiveDeviceCount(ctx, path)
}
func (store raidWriteFlowStore) RunAdd(ctx context.Context, path, member string) (string, error) {
	return store.session.Add(ctx, path, member)
}
func (store raidWriteFlowStore) Grow(ctx context.Context, path string, count uint64) error {
	return store.session.Grow(ctx, path, count)
}
func (store raidWriteFlowStore) RunRemove(ctx context.Context, path, member string) error {
	return store.session.Remove(ctx, path, member)
}
func (store raidWriteFlowStore) RunRecover(ctx context.Context, path, member string) error {
	return store.session.Recover(ctx, path, member)
}

func (store *raidWriteFlowStore) CheckCreateDestination(ctx context.Context, path string) error {
	return store.session.CheckCreateDestination(ctx, path)
}
