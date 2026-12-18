package inventory

import (
	"context"
	"errors"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
)

type geometryHost struct {
	*fixtureHost
	fail bool
}

func (h *geometryHost) Ext4Geometry(r Resource) (ext4info.Info, error) {
	if h.fail {
		return ext4info.Info{}, errors.New("metadata read failed")
	}
	return ext4info.Info{UUID: r.Identity.UUID, Bytes: 64 * 1024 * 1024, BlockBytes: 4096, State: 1, Checksum: true, OfflineResizeReady: true}, nil
}
func TestUnmountedFilesystemGeometryKeepsLastSuccessfulValueAcrossRepeatedFailures(t *testing.T) {
	h := &geometryHost{fixtureHost: host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":134217728,"serial":"one","fstype":"ext4","uuid":"fs1"}]}`)}
	c := New(h)
	s := c.Snapshot(context.Background(), true)
	fs := resource(t, s, "/dev/sdb", "filesystem")
	if fs.Capacity.FilesystemBytes == nil || *fs.Capacity.FilesystemBytes != "67108864" || fs.Details["ext4GeometryState"] != "fresh" {
		t.Fatal(fs)
	}
	h.fail = true
	for i := 0; i < 3; i++ {
		s = c.Snapshot(context.Background(), true)
		fs = resource(t, s, "/dev/sdb", "filesystem")
		if fs.Capacity.FilesystemBytes == nil || *fs.Capacity.FilesystemBytes != "67108864" || fs.Details["ext4GeometryState"] != "stale" {
			t.Fatalf("failure %d: %+v", i, fs)
		}
	}
}
