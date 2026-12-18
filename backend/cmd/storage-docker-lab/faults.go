package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

type stageFault struct {
	dockerapp.Native
	fail             string
	copies, verifies int
}

func (f *stageFault) Prepare(ctx context.Context, p dockerapp.Parameters) (dockerapp.Binding, error) {
	b, err := f.Native.Prepare(ctx, p)
	if err == nil && f.fail == "prepare" {
		err = errors.New("INJECTED_AFTER_PREPARE")
	}
	return b, err
}
func (f *stageFault) Stop(ctx context.Context) error {
	if f.fail == "stop" {
		return errors.New("INJECTED_BEFORE_STOP")
	}
	return f.Native.Stop(ctx)
}
func (f *stageFault) Copy(ctx context.Context, p dockerapp.Parameters) error {
	f.copies++
	if f.fail != "copy" {
		return f.Native.Copy(ctx, p)
	}
	if _, err := f.Check(ctx, p.Target, false); err != nil {
		return err
	}
	snapshot := f.Reader.Snapshot(ctx, true)
	if !enrolled(snapshot, p.Source.ResourceID, map[string]bool{}) || !enrolled(snapshot, p.Target.ResourceID, map[string]bool{}) {
		return errors.New("partial copy fixture requires enrolled source and destination")
	}
	source, err := appmount.Open(p.Source.Path, false)
	if err != nil {
		return err
	}
	defer source.Close()
	src, err := appmount.OpenAt(source, "m06-copy-metadata", false)
	if err != nil {
		return err
	}
	defer src.Close()
	fd, err := unix.Openat(int(src.Fd()), "literal O'Brien $value", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), "source fixture")
	defer file.Close()
	half := make([]byte, 16)
	if _, err = io.ReadFull(file, half); err != nil {
		return err
	}
	target, err := appmount.Open(p.Target.Path, false)
	if err != nil {
		return err
	}
	defer target.Close()
	dst, err := appmount.OpenAt(target, "m06-copy-metadata", true)
	if err != nil {
		return err
	}
	defer dst.Close()
	fd, err = unix.Openat(int(dst.Fd()), "literal O'Brien $value", unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	partial := os.NewFile(uintptr(fd), "partial fixture")
	defer partial.Close()
	if _, err = partial.Write(half); err != nil {
		return err
	}
	if err = partial.Sync(); err != nil {
		return err
	}
	return errors.New("INJECTED_DURING_PARTIAL_COPY: 16 source bytes copied; native rsync not yet completed")
}
func (f *stageFault) Verify(ctx context.Context, p dockerapp.Parameters) error {
	f.verifies++
	err := f.Native.Verify(ctx, p)
	if err == nil && f.fail == "verify" {
		err = errors.New("INJECTED_AFTER_NATIVE_VERIFY")
	}
	return err
}
func (f *stageFault) Switch(ctx context.Context, p dockerapp.Parameters) (string, error) {
	digest, err := f.Native.Switch(ctx, p)
	if err == nil && f.fail == "switch" {
		err = errors.New("INJECTED_AFTER_CONFIG_SWITCH")
	}
	return digest, err
}
func (f *stageFault) Start(ctx context.Context, b dockerapp.Binding) error {
	err := f.Native.Start(ctx, b)
	if err == nil && f.fail == "start" {
		err = errors.New("INJECTED_AFTER_NATIVE_START: new target may already contain new writes")
	}
	return err
}
func faultSequence(ctx context.Context, reader *inventory.Collector, tasks *execution.Manager) (any, error) {
	draft := dockerapp.Draft{Kind: "migrate", MountPoint: "/mnt/m05-3d0a-purpose-layout-4k", Path: "/mnt/m05-3d0a-purpose-layout-4k/docker phase faults"}
	snapshot := reader.Snapshot(ctx, true)
	for _, r := range snapshot.Resources {
		if r.Kind == "filesystem" && strings.Contains(strings.Join(r.Mounts, "|"), draft.MountPoint) && enrolled(snapshot, r.ID, map[string]bool{}) {
			draft.ResourceID = r.ID
			break
		}
	}
	if draft.ResourceID == "" {
		return nil, errors.New("fixed enrolled fault target missing")
	}
	results := []map[string]any{}
	phases := []string{"prepare", "stop", "copy", "verify", "switch", "start", ""}
	for i, phase := range phases {
		provider := &stageFault{Native: dockerapp.Native{Reader: reader}, fail: phase}
		service := dockerapp.New(reader, tasks, provider, dockerapp.Store{Path: dockerapp.StatePath})
		if i > 0 {
			draft = dockerapp.Draft{Kind: "resume"}
		}
		preview, err := service.Preflight(ctx, draft, true)
		if err != nil {
			return results, err
		}
		job, err := service.Apply(ctx, preview.Plan, "m06-stage-"+phase+"-"+fmt.Sprint(time.Now().UnixNano()), preview.Confirmation, true, true)
		if err != nil {
			return results, err
		}
		for {
			job, err = tasks.Get(job.ID)
			if err != nil {
				return results, err
			}
			if job.State != "queued" && job.State != "running" {
				break
			}
			select {
			case <-ctx.Done():
				return results, ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
		state, _, err := (dockerapp.Store{Path: dockerapp.StatePath}).Load()
		if err != nil {
			return results, err
		}
		result := map[string]any{"injectedStage": phase, "task": job, "savedPhase": state.Phase, "copyCalls": provider.copies, "verifyCalls": provider.verifies, "status": service.Status(ctx)}
		results = append(results, result)
		if phase != "" {
			matched := false
			for _, step := range job.Steps {
				if strings.Contains(step.Error, "INJECTED_") {
					matched = true
				}
			}
			if job.State != "failed" || !matched {
				return results, errors.New("injected native failure was not recorded at its stage")
			}
		}
		if i >= 5 && (provider.copies != 0 || provider.verifies != 0) {
			return results, errors.New("post-switch recovery copied old data again")
		}
		if phase == "" && (job.State != "succeeded" || state.Phase != "active" || !service.Status(ctx).Ready) {
			return results, errors.New("final continuation did not become ready")
		}
	}
	return map[string]any{"status": "passed", "scope": "real production fixed workflow and native providers; named adapter failures before/after stages, with a real 16-byte partial target file; same destination continued, no rollback or erase", "results": results}, nil
}
