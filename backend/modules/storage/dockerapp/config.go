package dockerapp

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func replace(path string, original, updated []byte, mode os.FileMode) error {
	dir, err := appmount.Open(filepath.Dir(path), false)
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("DOCKER_CONFIG_UNTRUSTED")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("DOCKER_CONFIG_CHANGED")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".quickstart-docker-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(updated)
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return err
	}
	current, err = os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("DOCKER_CONFIG_CHANGED")
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return dir.Sync()
}

// checkInit checks the native service entry point without adapting its content.
// Vendor upgrades and administrator arguments remain owned by the service.
func (n Native) checkInit() error {
	init, _ := n.paths()
	info, err := os.Lstat(init)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Mode().Perm()&0111 == 0 {
		return errors.New("DOCKER_INIT_UNTRUSTED")
	}
	return nil
}
func (n Native) Switch(ctx context.Context, p Parameters) (string, error) {
	var written string
	err := lease.Run(ctx, "原子切换Docker data-root", func() error {
		if !stopped() {
			return errors.New("DOCKER_WRITERS_STILL_RUNNING")
		}
		if _, err := n.Check(ctx, p.Target, false); err != nil {
			return err
		}
		original, path, err := n.config(ctx)
		if err != nil {
			return err
		}
		if path == p.Target.Path {
			return registrationChanged()
		}
		if path != p.Source.Path || digest(original) != p.Runtime.ConfigDigest {
			return errors.New("DOCKER_SOURCE_CONFIG_CHANGED")
		}
		_, dir := n.paths()
		stage, err := os.MkdirTemp(dir, ".quickstart-dockerd-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		if err = os.WriteFile(filepath.Join(stage, "dockerd"), original, 0600); err != nil {
			return err
		}
		deltas := filepath.Join(stage, "delta")
		if err = os.Mkdir(deltas, 0700); err != nil {
			return err
		}
		// Use native UCI serialization: the Go tree writer does not escape
		// apostrophes correctly. Values remain literal argv, never shell code.
		if _, err = command(ctx, nil, "/sbin/uci", "-q", "-c", stage, "-t", deltas, "set", "dockerd.globals.data_root="+p.Target.Path); err != nil {
			return err
		}
		if _, err = command(ctx, nil, "/sbin/uci", "-q", "-c", stage, "-t", deltas, "commit", "dockerd"); err != nil {
			return err
		}
		roundTrip, err := command(ctx, nil, "/sbin/uci", "-q", "-c", stage, "-t", deltas, "get", "dockerd.globals.data_root")
		if err != nil || strings.TrimSuffix(string(roundTrip), "\n") != p.Target.Path {
			return errors.New("DOCKER_CONFIG_ROUNDTRIP_FAILED")
		}
		updated, err := os.ReadFile(filepath.Join(stage, "dockerd"))
		if err != nil {
			return err
		}
		current, _, err := n.config(ctx)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, original) {
			return errors.New("DOCKER_CONFIG_CHANGED")
		}
		info, err := os.Stat(filepath.Join(dir, "dockerd"))
		if err != nil {
			return err
		}
		if err := replace(filepath.Join(dir, "dockerd"), original, updated, info.Mode().Perm()); err != nil {
			return err
		}
		written = digest(updated)
		return nil
	})
	return written, err
}
