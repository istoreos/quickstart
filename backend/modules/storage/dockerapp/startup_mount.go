package dockerapp

import (
	"bytes"
	"context"
	"errors"
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

// GuardReady is called only by an explicit QuickStart operation. It restores
// only an absent, already registered UUID mount. The
// ordinary fast path is read-only, including when a migration holds the lease.
func GuardReady(ctx context.Context, store Store, native Native) error {
	initial := GuardCheck(ctx, store, native)
	if initial == nil {
		return nil
	}
	state, raw, err := store.Load()
	if err != nil {
		return err
	}
	if len(raw) == 0 || state.Phase != "active" && state.Phase != "starting" {
		return initial
	}
	cfg, e := native.Configuration(ctx)
	if e != nil {
		return e
	}
	if e = configurationMatches(state, cfg); e != nil {
		return e
	}
	b := state.Parameters.Target
	s := native.Reader.Snapshot(ctx, true)
	if err = checkProof(s, b, true); err != nil {
		return err
	}
	r, _ := s.Resource(b.ResourceID)
	if len(r.Mounts) != 0 {
		return initial
	}
	restore := func(held context.Context) error {
		_, current, err := store.Load()
		if err != nil {
			return err
		}
		if !bytes.Equal(raw, current) {
			return errors.New("DOCKER_STATE_CHANGED")
		}
		cfg, err := native.Configuration(held)
		if err != nil {
			return err
		}
		if err = configurationMatches(state, cfg); err != nil {
			return err
		}
		// An overmounted wrong UUID or overlay directory is never replaced by
		// startup. An ordinary absent /mnt child may be created for mounting.
		f, err := appmount.Open(b.MountPoint, false)
		if err == nil {
			location, e := appmount.Location(f)
			f.Close()
			if e != nil {
				return e
			}
			if location.Target == b.MountPoint {
				return errors.New("DOCKER_MOUNT_CONFLICT: 目标已有其他挂载，未自动替换")
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if err = native.mountExisting(held, b, false); err != nil {
			return err
		}
		return GuardCheck(held, store, native)
	}
	if lease.Held(ctx) {
		return restore(ctx)
	}
	manager := execution.New(native.Reader, "/etc/quickstart/storage/tasks")
	return manager.WithHostLease(ctx, restore)
}
