package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/raidrestore"
	"github.com/istoreos/quickstart/backend/service"
)

func selectedRestore(ctx context.Context, f fixture, reader *inventory.Collector, array inventory.Resource, inject bool) (any, error) {
	// Stop only the verified task-owned array on the first attempt. A readonly
	// partial assembly is deliberately retained for an explicit config-only retry.
	if array.ID != "" && !array.ReadOnly {
		if _, e := command(ctx, "umount", f.Mount); e != nil {
			return nil, e
		}
		if _, e := command(ctx, "mdadm", "--stop", f.Array); e != nil {
			return nil, e
		}
	}
	native := raidrestore.Native{Reader: reader, ReadConfigured: service.RaidConfiguredArrays, SaveSelected: service.SaveSelectedRaidConfiguration}
	if inject {
		native.SaveSelected = func(context.Context, mdadmconfig.Array) error {
			return errors.New("injected selected configuration failure; assembled MD retained")
		}
	}
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	svc := raidrestore.New(reader, tasks, native)
	discovery := svc.Discover(ctx)
	preview, e := svc.Preview(ctx, f.UUID, true)
	if e != nil {
		return map[string]any{"discovery": discovery}, e
	}
	f.Array = preview.Parameters.Device
	if e = save(f); e != nil {
		return nil, e
	}
	task, e := svc.Apply(ctx, preview.Plan, "m08-selected-"+time.Now().UTC().Format("20060102T150405.000000000"), preview.Parameters.UUID, true)
	if e != nil {
		return nil, e
	}
	for {
		task, e = tasks.Get(task.ID)
		if e != nil {
			return nil, e
		}
		if task.State != "queued" && task.State != "running" {
			break
		}
		select {
		case <-ctx.Done():
			return task, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	expected := "succeeded"
	if inject {
		expected = "failed"
	}
	if task.State != expected {
		return task, errors.New("unexpected selected restore outcome")
	}
	snapshot := reader.Snapshot(ctx, true)
	found := false
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && r.CurrentPath == f.Array && own(r, snapshot) {
			actual, _ := mdadmconfig.NormalizeUUID(r.Identity.UUID)
			if actual == preview.Parameters.UUID && r.ReadOnly {
				found = true
			}
		}
	}
	if !found {
		return task, errors.New("readonly selected assembly not preserved")
	}
	// Mount the already assembled fixture readonly solely to verify its file.
	if _, e = command(ctx, "mount", "-o", "ro", f.Array, f.Mount); e != nil {
		return task, e
	}
	raw, e := os.ReadFile(filepath.Join(f.Mount, "sentinel"))
	if e != nil {
		return task, e
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if hash != f.Hash {
		return task, errors.New("restored file mismatch")
	}
	if _, e = command(ctx, "umount", f.Mount); e != nil {
		return task, e
	}
	return map[string]any{"task": task, "discovery": discovery, "preview": preview, "readonlyAssembly": true, "fileHash": hash, "configurationFailureInjected": inject, "scope": "native selected UUID assembly; configuration is skipped only in explicit fault case; actual original data retained"}, nil
}
func restoreFixtureImages(ctx context.Context, f fixture) (any, error) {
	devices := map[string]string{}
	for _, path := range f.Images {
		key, e := labsource.VerifyImage(path)
		if e != nil {
			return nil, e
		}
		mapped, e := command(ctx, "losetup", "-j", path)
		if e != nil {
			return nil, e
		}
		device := ""
		if mapped == "" {
			device, e = command(ctx, "losetup", "--find", "--show", "--sector-size", sectorString(), path)
		} else {
			if strings.Contains(mapped, "\n") {
				return nil, errors.New("multiple loop bindings")
			}
			device, _, _ = strings.Cut(mapped, ":")
		}
		if e != nil {
			return nil, e
		}
		actual, e := labsource.Verify(filepath.Base(device))
		if e != nil || actual != key {
			return nil, errors.New("enrollment mismatch")
		}
		devices[path] = device
	}
	return devices, nil
}
