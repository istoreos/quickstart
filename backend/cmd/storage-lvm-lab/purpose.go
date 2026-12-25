package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"golang.org/x/sys/unix"
)

type purposeFault struct {
	ext4.System
	fail   bool
	clears int
}

func (p *purposeFault) ClearHeader(ctx context.Context, intent ext4.BlockIntent) error {
	p.clears++
	if p.fail {
		return errors.New("M05_INJECTED_BEFORE_HEADER_CLEAR: all partition entries already created")
	}
	return p.System.ClearHeader(ctx, intent)
}
func hashRange(path string, start, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, io.NewSectionReader(f, start, size))
	return hex.EncodeToString(h.Sum(nil)), err
}

func purposeProbe(ctx context.Context, mode string) (map[string]any, error) {
	r := map[string]any{"kind": "production-purpose-signed-plan", "physicalHardware": false, "mode": mode}
	sector := "512"
	if strings.HasSuffix(mode, "4k") {
		sector = "4096"
	}
	freeRange := strings.Contains(mode, "free")
	scoped := strings.Contains(mode, "scoped") || freeRange
	fault := strings.Contains(mode, "fault")
	image := filepath.Join(labsource.BaseDir, "m05-3d0a-"+mode+".img")
	r["image"] = image
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return r, err
	}
	err = f.Truncate(1024 * 1024 * 1024)
	if err == nil {
		err = f.Sync()
	}
	f.Close()
	if err != nil {
		return r, err
	}
	if err = labsource.Enroll(image); err != nil {
		return r, err
	}
	device, err := command(ctx, "losetup", "--find", "--show", "--partscan", "--sector-size", sector, image)
	if err != nil {
		return r, err
	}
	key, err := labsource.Verify(filepath.Base(device))
	if err != nil || !strings.HasPrefix(key, "test-image:") {
		return r, errors.New("purpose test image not verified")
	}
	reader := inventory.New(inventory.SystemHost{})
	sourceID := ""
	for _, v := range reader.Snapshot(ctx, true).Resources {
		if v.Kind == "disk" && v.CurrentPath == device && v.Identity.Key == key && !v.Protected && !v.ReadOnly {
			sourceID = v.ID
		}
	}
	if sourceID == "" {
		return r, errors.New("purpose disposable source not found")
	}
	var before ext4.GPT
	hashes := []string{}
	if scoped {
		lock, e := os.OpenFile("/etc/quickstart/storage/writer.lock", os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return r, e
		}
		defer lock.Close()
		if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
			return r, e
		}
		prep := lease.WithLock(ctx, lock)
		args := []string{"--script", device, "mklabel", "gpt", "mkpart", "retained-head", "ext4", "1MiB", "64MiB"}
		if !freeRange {
			args = append(args, "mkpart", "selected", "ext4", "64MiB", "960MiB")
		}
		args = append(args, "mkpart", "retained-tail", "ext4", "960MiB", "1023MiB")
		_, e = command(prep, "parted", args...)
		if e != nil {
			return r, e
		}
		// Nonzero boundary sentinels are fixture data, never user disk data.
		d, e := os.OpenFile(device, os.O_RDWR, 0)
		if e != nil {
			return r, e
		}
		for _, offset := range []int64{1024 * 1024, 960 * 1024 * 1024} {
			_, e = d.WriteAt([]byte("M05 retained boundary sentinel "+mode), offset)
			if e != nil {
				d.Close()
				return r, e
			}
		}
		e = d.Sync()
		d.Close()
		if e != nil {
			return r, e
		}
		s := reader.Snapshot(ctx, true)
		parent, _ := s.Resource(sourceID)
		if freeRange {
			var head inventory.Resource
			for _, v := range s.Resources {
				if v.Kind == "partition" && len(v.Parents) == 1 && v.Parents[0] == parent.ID && v.Details["partitionNumber"] == "1" {
					head = v
				}
			}
			if head.ID == "" {
				return r, errors.New("free-range retained head missing")
			}
			if _, e = command(prep, "mkfs.ext4", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=0,lazy_journal_init=0", head.CurrentPath); e != nil {
				return r, e
			}
			mount := "/mnt/m05-3d0a-" + mode + "-retained"
			if e = (ext4.System{}).Mount(prep, head, mount); e != nil {
				return r, e
			}
			file, e := os.OpenFile(filepath.Join(mount, "retained.txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return r, e
			}
			_, e = file.WriteString("retained ordinary files remain mounted during sibling layout\n")
			if e == nil {
				e = file.Sync()
			}
			file.Close()
			if e != nil {
				return r, e
			}
			if e = (ext4.System{}).Unmount(prep, mount); e != nil {
				return r, e
			}
			if _, e = command(prep, "mount", "-t", "ext4", "-o", "ro,noload", head.CurrentPath, mount); e != nil {
				return r, e
			}
			r["retainedMountedFilesystem"] = mount
			s = reader.Snapshot(ctx, true)
		}
		before, e = (ext4.System{}).GPT(ctx, parent)
		if e != nil {
			return r, e
		}
		for _, spec := range [][2]int64{{1024 * 1024, 63 * 1024 * 1024}, {960 * 1024 * 1024, 63 * 1024 * 1024}} {
			h, e := hashRange(device, spec[0], spec[1])
			if e != nil {
				return r, e
			}
			hashes = append(hashes, h)
		}
		for _, v := range s.Resources {
			if !freeRange && v.Kind == "partition" && len(v.Parents) == 1 && v.Parents[0] == sourceID && v.Details["partitionNumber"] == "2" {
				sourceID = v.ID
			}
			if freeRange && v.Kind == "unallocated-range" && len(v.Parents) == 1 && v.Parents[0] == parent.ID && v.Capacity.BlockBytes != nil && *v.Capacity.BlockBytes == "939524096" {
				sourceID = v.ID
			}
		}
		if e = unix.Flock(int(lock.Fd()), unix.LOCK_UN); e != nil {
			return r, e
		}
	}
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-lab-tasks-3d0a")
	files := ext4.New(reader, tasks, ext4.System{})
	apps := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	blocks := &purposeFault{fail: fault}
	service := purpose.New(reader, tasks, blocks, files, apps)
	draft := purpose.Draft{Kind: "prepare-purpose-layout", ResourceID: sourceID, Uses: []purpose.Use{{Purpose: "files", Bytes: "67108864"}, {Purpose: "apps", Remaining: true}}, MountPoint: "/mnt/m05-3d0a-" + mode}
	view, err := service.Preflight(ctx, draft, true)
	r["preview"] = view
	if err != nil {
		return r, err
	}
	if view.Plan == nil {
		return r, errors.New("purpose preview unexpectedly blocked")
	}
	task, err := service.Apply(ctx, *view.Plan, "m05-3d0a-"+mode, view.Confirmation, true, true)
	if err != nil {
		return r, err
	}
	for {
		task, err = tasks.Get(task.ID)
		if err != nil {
			return r, err
		}
		if task.State != "queued" && task.State != "running" {
			break
		}
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	r["task"], r["inventoryAfter"], r["clearCalls"] = task, reader.Snapshot(ctx, true), blocks.clears
	if scoped {
		s := reader.Snapshot(ctx, true)
		var parent inventory.Resource
		for _, v := range s.Resources {
			if v.CurrentPath == device && v.Kind == "disk" {
				parent = v
			}
		}
		after, e := (ext4.System{}).GPT(ctx, parent)
		if e != nil {
			return r, e
		}
		changed := []uint32{}
		if !freeRange {
			changed = append(changed, 2)
		}
		for _, part := range view.Parts {
			if part.Number != 2 || freeRange {
				changed = append(changed, part.Number)
			}
		}
		if e = before.Retained(after, changed); e != nil {
			return r, e
		}
		actual := []string{}
		for _, spec := range [][2]int64{{1024 * 1024, 63 * 1024 * 1024}, {960 * 1024 * 1024, 63 * 1024 * 1024}} {
			h, e := hashRange(device, spec[0], spec[1])
			if e != nil {
				return r, e
			}
			actual = append(actual, h)
		}
		r["boundaryHashesBefore"], r["boundaryHashesAfter"] = hashes, actual
		if hashes[0] != actual[0] || hashes[1] != actual[1] {
			return r, errors.New("retained boundary bytes changed")
		}
		r["retainedRawEntriesUnchanged"] = true
	}
	if fault {
		if !purposeFaultObserved(task) {
			return r, fmt.Errorf("unexpected fault result: %s %s", task.State, task.Error)
		}
		r["expectedFailureObserved"] = true
	} else if task.State != "succeeded" {
		return r, fmt.Errorf("purpose task failed: %s", task.Error)
	}
	replayed, err := service.Apply(ctx, *view.Plan, "m05-3d0a-"+mode, view.Confirmation, true, true)
	if err != nil {
		return r, err
	}
	if replayed.ID != task.ID {
		return r, errors.New("purpose idempotency mismatch")
	}
	r["sameTaskOnReplay"] = true
	return r, nil
}

func purposeFaultObserved(task execution.Task) bool {
	if task.State != "failed" {
		return false
	}
	for _, step := range task.Steps {
		if strings.Contains(step.Error, "M05_INJECTED_BEFORE_HEADER_CLEAR") {
			return true
		}
	}
	return false
}
func verifyPurposeFault(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "production-purpose-failure-readonly-verification", "physicalHardware": false, "noDestructiveReplay": true}
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/lvm-lab-tasks-3d0a")
	task, err := tasks.LookupKey("m05-3d0a-purpose-scoped-fault-4k")
	if err != nil {
		return r, err
	}
	r["task"] = task
	if !purposeFaultObserved(task) {
		return r, errors.New("expected stored fault missing")
	}
	var p purpose.Parameters
	if err = json.Unmarshal(task.Plan.Request.Parameters, &p); err != nil {
		return r, err
	}
	p.Before.Entries = p.BeforeEntries
	key, err := labsource.Verify(filepath.Base(p.Parent.CurrentPath))
	if err != nil || key != p.Parent.Identity.Key {
		return r, errors.New("original fault fixture identity changed")
	}
	table, err := (ext4.System{}).GPT(ctx, p.Parent)
	if err != nil {
		return r, err
	}
	if err = p.Before.Retained(table, []uint32{2, 4}); err != nil {
		return r, err
	}
	s := reader.Snapshot(ctx, true)
	for _, part := range p.Parts {
		found := false
		for _, v := range s.Resources {
			if v.Kind == "partition" && len(v.Parents) == 1 && v.Parents[0] == p.Parent.ID && v.Details["partitionNumber"] == fmt.Sprint(part.Number) {
				if v.Filesystem != "" || v.Details["pvUUID"] != "" || len(v.Mounts) > 0 {
					return r, errors.New("failure unexpectedly continued formatting or pool creation")
				}
				found = true
			}
		}
		if !found {
			return r, errors.New("completed partition missing after failure")
		}
	}
	actual := []string{}
	for _, spec := range [][2]int64{{1024 * 1024, 63 * 1024 * 1024}, {960 * 1024 * 1024, 63 * 1024 * 1024}} {
		h, e := hashRange(p.Parent.CurrentPath, spec[0], spec[1])
		if e != nil {
			return r, e
		}
		actual = append(actual, h)
	}
	{ // Compute the expected hash from the deterministic fixture bytes.
		prefix := []byte("M05 retained boundary sentinel purpose-scoped-fault-4k")
		hash := sha256.New()
		hash.Write(prefix)
		zero := make([]byte, 1024*1024)
		remaining := 63*1024*1024 - len(prefix)
		for remaining > 0 {
			n := min(remaining, len(zero))
			hash.Write(zero[:n])
			remaining -= n
		}
		expected := hex.EncodeToString(hash.Sum(nil))
		if actual[0] != expected || actual[1] != expected {
			return r, errors.New("retained fault boundary hash changed")
		}
	}
	r["boundaryHashesAfter"], r["retainedRawEntriesUnchanged"], r["completedPartitionsRetainedWithoutFSOrPV"], r["inventoryAfter"] = actual, true, true, s
	files := ext4.New(reader, tasks, ext4.System{})
	apps := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	service := purpose.New(reader, tasks, ext4.System{}, files, apps)
	same, err := service.Apply(ctx, task.Plan, "m05-3d0a-purpose-scoped-fault-4k", p.Parent.Name, true, true)
	if err != nil {
		return r, err
	}
	if same.ID != task.ID {
		return r, errors.New("failed purpose task replayed")
	}
	r["sameFailedTaskOnReplay"] = true
	return r, nil
}
