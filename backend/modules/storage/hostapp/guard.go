package hostapp

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"os"
)

func GuardReady(ctx context.Context, store Store, n Native) error {
	return guardReady(ctx, store, n, false)
}
func GuardIncusReady(ctx context.Context, store Store, n Native) error {
	return guardReady(ctx, store, n, true)
}
func guardReady(ctx context.Context, store Store, n Native, incusOnly bool) error {
	st, raw, e := store.Load()
	if e != nil {
		return e
	}
	if len(raw) == 0 {
		return errors.New("LIGHTHOST_GUARD_REGISTRATION_MISSING")
	}
	if st.Phase != "active" && st.Phase != "starting" && !(incusOnly && (st.Phase == "preparing" || st.Phase == "configured")) {
		return errors.New("LIGHTHOST_HANDOFF_INCOMPLETE")
	}
	cfg, e := n.Configuration(ctx)
	if e != nil {
		return e
	}
	if e = checkConfiguration(st, cfg); e != nil {
		return e
	}
	path, e := command(ctx, "/sbin/uci", "-q", "get", "lighthost.@lighthost[0].data_dir")
	if e != nil || string(path) != st.Management.Path+"\n" {
		return registrationChanged()
	}
	if e = appvolume.CheckProof(n.Reader.Snapshot(ctx, true), st.Management, true, "lighthost-management"); e != nil {
		return e
	}
	_, e = n.Check(ctx, st.Management)
	if e != nil {
		snapshot := n.Reader.Snapshot(ctx, true)
		r, ok := snapshot.Resource(st.Management.ResourceID)
		if !ok || len(r.Mounts) != 0 {
			return e
		}
		restore := func(held context.Context) error {
			_, current, e := store.Load()
			if e != nil || digest(current) != digest(raw) {
				return errors.New("LIGHTHOST_STATE_CHANGED")
			}
			cfg, e := n.Configuration(held)
			if e != nil {
				return e
			}
			if e = checkConfiguration(st, cfg); e != nil {
				return e
			}
			f, e := appmount.Open(st.Management.MountPoint, false)
			if e == nil {
				m, e := appmount.Location(f)
				f.Close()
				if e != nil {
					return e
				}
				if m.Target == st.Management.MountPoint {
					return errors.New("LIGHTHOST_WRONG_MOUNT_NOT_REPLACED")
				}
			} else if !os.IsNotExist(e) {
				return e
			}
			if e = n.volume().MountExisting(held, st.Management, false); e != nil {
				return e
			}
			_, e = n.Check(held, st.Management)
			return e
		}
		if lease.Held(ctx) {
			e = restore(ctx)
		} else {
			e = execution.New(n.Reader, "/etc/quickstart/storage/tasks").WithHostLease(ctx, restore)
		}
		if e != nil {
			return e
		}
	}
	if _, e = n.Prerequisites(ctx, st.Management); e != nil {
		return e
	}
	if incusOnly && st.Pool == nil && st.Intent.Source != nil {
		r, ok := n.Reader.Snapshot(ctx, true).Resource(st.Intent.Source.Resource.ID)
		if !ok || !sameGeometry(r, st.Intent.Source.Resource) {
			return errors.New("LIGHTHOST_APPROVED_SOURCE_CHANGED")
		}
		if r.Details["pvUUID"] != "" {
			return errors.New("LIGHTHOST_PARTIAL_POOL_NEEDS_OWNER_REVIEW: 主机来源已有部分创建事实但尚未核实所有者接收；保留现场，不自动启动或清空")
		}
		if e = n.checkUnchangedSource(ctx, n.Reader.Snapshot(ctx, true), *st.Intent.Source); e != nil {
			return e
		}
	}
	if st.Pool != nil {
		if e = n.CheckPool(ctx, *st.Pool); e != nil {
			return e
		}
		name, e := command(ctx, "/sbin/uci", "-q", "get", "lighthost.@lighthost[0].storage_pool")
		if e != nil || string(name) != st.Pool.Name+"\n" {
			return errors.New("LIGHTHOST_POOL_CONFIG_CHANGED")
		}
	}
	return nil
}
