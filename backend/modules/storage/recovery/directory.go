package recovery

import (
	"context"
	"errors"
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
)

// Backup storage is an ordinary mounted EXT4 directory. It does not acquire
// Docker's purpose or become an application data-root merely by being used.
func BindDirectory(ctx context.Context, r Reader, id, path string) (appvolume.Binding, uint64, error) {
	n := appvolume.Native{Reader: r, Purpose: "docker"}
	mount, root, inode, e := n.Directory(ctx, path)
	if e != nil {
		return appvolume.Binding{}, 0, e
	}
	b, e := appvolume.Proof(r.Snapshot(ctx, true), id, path, mount, root, false, "docker")
	if e != nil {
		return b, 0, e
	}
	b.Inode = inode
	f, free, e := OpenDirectory(ctx, r, b)
	if e == nil {
		f.Close()
	}
	return b, free, e
}
func OpenDirectory(ctx context.Context, r Reader, b appvolume.Binding) (*os.File, uint64, error) {
	snapshot := r.Snapshot(ctx, true)
	for _, a := range snapshot.Resources {
		if a.ID == b.ResourceID && (a.Protected || a.ReadOnly) {
			return nil, 0, errors.New("RECOVERY_DIRECTORY_PROTECTED")
		}
		for _, consumer := range a.Consumers {
			if appmount.Clean(consumer.Destination) && (appmount.Within(b.Path, consumer.Destination) || appmount.Within(consumer.Destination, b.Path)) {
				return nil, 0, errors.New("RECOVERY_DIRECTORY_APPLICATION_OVERLAP")
			}
		}
	}
	for _, binding := range b.Ancestry {
		for _, a := range snapshot.Resources {
			if binding != a.ID+"|"+a.Identity.Key {
				continue
			}
			if a.Owner == "incus" || a.ReadOnly {
				return nil, 0, errors.New("RECOVERY_DIRECTORY_OWNER_OR_READ_ONLY")
			}
			if a.Kind == "thin-pool" {
				if e := lvm.CheckPoolWrite(a); e != nil {
					return nil, 0, e
				}
			}
		}
	}
	return (appvolume.Native{Reader: r, Purpose: "docker"}).Open(ctx, b, false)
}
