package inventory

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"golang.org/x/sys/unix"
)

func (SystemHost) Ext4Geometry(r Resource) (ext4info.Info, error) {
	if r.Capacity.BlockBytes == nil || r.Details["majorMinor"] == "" {
		return ext4info.Info{}, fmt.Errorf("EXT4 block identity unknown")
	}
	size, err := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
	if err != nil {
		return ext4info.Info{}, err
	}
	fd, err := unix.Open(r.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return ext4info.Info{}, err
	}
	f := os.NewFile(uintptr(fd), r.CurrentPath)
	defer f.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return ext4info.Info{}, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != r.Details["majorMinor"] {
		return ext4info.Info{}, fmt.Errorf("EXT4 block instance changed")
	}
	return ext4info.Read(f, size, r.Identity.UUID)
}
func (c *Collector) ext4Geometry(ctx context.Context, s *Snapshot) {
	host, ok := c.host.(interface {
		Ext4Geometry(Resource) (ext4info.Info, error)
	})
	if !ok {
		return
	}
	release, err := blockprobe.Read(ctx)
	if err != nil {
		c.source(s, "ext4-geometry", err)
		return
	}
	defer release()
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind != "filesystem" || r.Filesystem != "ext4" {
			continue
		}
		info, err := host.Ext4Geometry(*r)
		r.Details = ensure(r.Details)
		r.Details["ext4GeometryState"] = "unknown"
		if err == nil {
			value := strconv.FormatUint(info.Bytes, 10)
			r.Capacity.FilesystemBytes = &value
			r.Capacity.Source = "lsblk+ext4-superblock"
			r.Details["ext4GeometrySource"] = "ext4-superblock"
			r.Details["ext4GeometryState"], r.Details["ext4GeometrySampledAt"], r.Details["ext4SuperblockState"] = "fresh", s.SampledAt, strconv.FormatUint(uint64(info.State), 10)
			r.Details["ext4OfflineResizeReady"] = strconv.FormatBool(info.OfflineResizeReady)
		} else {
			r.Details["ext4GeometryError"] = err.Error()
			if c.last != nil {
				if old, found := c.last.Resource(r.ID); found && old.Details["ext4GeometrySampledAt"] != "" && old.Capacity.FilesystemBytes != nil {
					r.Capacity.FilesystemBytes = old.Capacity.FilesystemBytes
					r.Details["ext4GeometryState"], r.Details["ext4GeometrySampledAt"] = "stale", old.Details["ext4GeometrySampledAt"]
				}
			}
		}
		c.source(s, "ext4-geometry:"+r.ID, err)
	}
}
