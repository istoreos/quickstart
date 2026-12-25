package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

func verifySpaceChange(ctx context.Context, reader *inventory.Collector, tasks *execution.Manager) (any, error) {
	history, err := tasks.List()
	if err != nil {
		return nil, err
	}
	for i := len(history) - 1; i >= 0; i-- {
		job := history[i]
		matched := false
		for _, step := range job.Steps {
			if strings.Contains(step.Error, "DOCKER_SPACE_CHANGED") {
				matched = true
			}
		}
		if !matched {
			continue
		}
		var p dockerapp.Parameters
		if json.Unmarshal(job.Plan.Request.Parameters, &p) != nil || !enrolled(reader.Snapshot(ctx, true), p.Target.ResourceID, map[string]bool{}) {
			return nil, errors.New("enrolled recorded capacity task required")
		}
		root, err := appmount.Open(p.Target.Path, false)
		if err != nil {
			return nil, err
		}
		names, err := root.Readdirnames(-1)
		root.Close()
		if err != nil || len(names) > 0 {
			return nil, errors.New("capacity target no longer empty")
		}
		config, err := os.ReadFile("/etc/config/dockerd")
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(config)
		if fmt.Sprintf("%x", hash) != p.Runtime.ConfigDigest {
			return nil, errors.New("data-root config changed")
		}
		if _, err = os.Stat(p.Target.MountPoint + "/m06-capacity-filler"); !os.IsNotExist(err) {
			return nil, errors.New("test filler was not removed")
		}
		return map[string]any{"status": "passed", "task": job, "targetDataRootStayedEmpty": true, "sourceConfigUnchanged": true, "onlyLabFillerRemoved": true, "scope": "read-only verification of real space-drop refusal; earlier helper misclassified stopped docker info's null output; no copy or task replay"}, nil
	}
	return nil, errors.New("recorded native capacity refusal missing")
}

type capacityFault struct {
	dockerapp.Native
	target dockerapp.Binding
	parent *os.File
	inode  uint64
}

func (f *capacityFault) Stop(ctx context.Context) error {
	if err := f.Native.Stop(ctx); err != nil {
		return err
	}
	if _, err := f.Check(ctx, f.target, false); err != nil {
		return err
	}
	root, err := appmount.Open(f.target.MountPoint, false)
	if err != nil {
		return err
	}
	f.parent = root
	fd, err := unix.Openat(int(root.Fd()), "m06-capacity-filler", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), "m06-capacity-filler")
	defer file.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return err
	}
	f.inode = stat.Ino
	chunk := make([]byte, 64*1024)
	for {
		var fs unix.Statfs_t
		if err = unix.Fstatfs(fd, &fs); err != nil {
			return err
		}
		if fs.Bavail*uint64(fs.Bsize) <= 20*1024*1024 {
			break
		}
		if _, err = file.Write(chunk); err != nil {
			return err
		}
	}
	return file.Sync()
}
func (f *capacityFault) cleanup() error {
	if f.parent == nil {
		return nil
	}
	defer f.parent.Close()
	if f.inode == 0 {
		return nil
	}
	var stat unix.Stat_t
	if err := unix.Fstatat(int(f.parent.Fd()), "m06-capacity-filler", &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if stat.Ino != f.inode || stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("test filler identity changed")
	}
	if err := unix.Unlinkat(int(f.parent.Fd()), "m06-capacity-filler", 0); err != nil {
		return err
	}
	return unix.Syncfs(int(f.parent.Fd()))
}
func spaceChange(ctx context.Context, reader *inventory.Collector, tasks *execution.Manager) (any, error) {
	native := dockerapp.Native{Reader: reader}
	fault := &capacityFault{Native: native}
	defer fault.cleanup()
	service := dockerapp.New(reader, tasks, fault, dockerapp.Store{Path: dockerapp.StatePath})
	draft := dockerapp.Draft{Kind: "migrate", MountPoint: "/mnt/m05-3d0a-purpose-layout-verified-4k", Path: "/mnt/m05-3d0a-purpose-layout-verified-4k/docker cold-copy"}
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "filesystem" && strings.Contains(strings.Join(r.Mounts, "|"), draft.MountPoint) && enrolled(reader.Snapshot(ctx, true), r.ID, map[string]bool{}) {
			draft.ResourceID = r.ID
			break
		}
	}
	if draft.ResourceID == "" {
		return nil, errors.New("fixed enrolled capacity target missing")
	}
	preview, err := service.Preflight(ctx, draft, true)
	if err != nil {
		return nil, err
	}
	fault.target = preview.Target
	job, err := service.Apply(ctx, preview.Plan, "m06-capacity-"+fmt.Sprint(time.Now().UnixNano()), preview.Confirmation, true, true)
	if err != nil {
		return nil, err
	}
	for {
		job, err = tasks.Get(job.ID)
		if err != nil {
			return nil, err
		}
		if job.State != "running" && job.State != "queued" {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	result := map[string]any{"task": job, "preview": preview, "scope": "real native Stop, bound checksum dry-run and target space gate; lab adapter fills only a new enrolled filesystem fixture file after Stop"}
	if job.State != "failed" {
		return result, errors.New("capacity decline did not stop task before copying")
	}
	failed := false
	for _, step := range job.Steps {
		if strings.Contains(step.Error, "DOCKER_SPACE_CHANGED") {
			failed = true
		}
	}
	if !failed {
		return result, errors.New("task failed for another reason")
	}
	root, err := appmount.Open(preview.Target.Path, false)
	if err != nil {
		return result, err
	}
	names, err := root.Readdirnames(-1)
	root.Close()
	if err != nil || len(names) != 0 {
		return result, errors.New("real copy wrote into target after space change")
	}
	var params dockerapp.Parameters
	if json.Unmarshal(preview.Plan.Request.Parameters, &params) != nil {
		return result, errors.New("invalid native plan")
	}
	actual, err := native.Inspect(ctx)
	if err != nil || actual.Path != params.Source.Path || actual.ConfigDigest != params.Runtime.ConfigDigest {
		return result, errors.New("space failure changed data-root config")
	}
	if err = fault.cleanup(); err != nil {
		return result, err
	}
	fault.parent = nil
	result["status"] = "passed"
	result["targetDataRootStayedEmpty"] = true
	result["sourceConfigUnchanged"] = true
	result["onlyLabFillerRemoved"] = true
	return result, nil
}
