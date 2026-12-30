package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type legacyReader struct {
	s      inventory.Snapshot
	calls  int
	before func(int)
}

func (r *legacyReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.calls++
	if r.before != nil {
		r.before(r.calls)
	}
	return r.s
}
func legacyFixture() *legacyReader {
	r := &legacyReader{s: inventory.Snapshot{ReadState: inventory.Fresh}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		r.s.Sources = append(r.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	r.s.Capabilities = []inventory.Capability{{Feature: "raid", State: "ready"}, {Feature: "partition", State: "ready"}, {Feature: "ext4", State: "ready"}, {Feature: "ext4-mount", State: "ready"}, {Feature: "persistent-mount", State: "ready"}, {Feature: "mount", State: "ready"}, {Feature: "smart", State: "ready"}, {Feature: "raid:raid1", State: "ready"}}
	size := "100663296"
	for _, path := range []string{"/dev/sdb", "/dev/sdc"} {
		r.s.Resources = append(r.s.Resources, inventory.Resource{ID: path, CurrentPath: path, Kind: "disk", Capacity: inventory.Capacity{BlockBytes: &size}, Revision: "r1", Identity: inventory.Identity{Key: "serial:" + path, Reliable: true}, ReadState: inventory.Fresh})
	}
	return r
}

func TestRaidDeletePreflightRejectsArrayPartitionsBeforeTaskAdmission(t *testing.T) {
	s := inventory.Snapshot{Resources: []inventory.Resource{
		{ID: "array", Kind: "md", CurrentPath: "/dev/md1", Parents: []string{"first", "second"}},
		{ID: "first", Kind: "partition", CurrentPath: "/dev/sdc1"},
		{ID: "second", Kind: "partition", CurrentPath: "/dev/sdd1"},
		{ID: "child", Kind: "partition", CurrentPath: "/dev/md1p1", Parents: []string{"array"}},
	}}
	if err := validateRaidImpact(s, "/dev/md1", []string{"/dev/sdc1", "/dev/sdd1"}, "", "", "raid/delete"); err == nil || !strings.Contains(err.Error(), "RAID_PARTITIONS_EXIST") {
		t.Fatal("array partition was admitted for RAID deletion", err)
	}
	s.Resources = s.Resources[:3]
	if err := validateRaidImpact(s, "/dev/md1", []string{"/dev/sdc1", "/dev/sdd1"}, "", "", "raid/delete"); err != nil {
		t.Fatal("empty array was rejected", err)
	}
}

type fakeLegacyMask struct{ parents *[]string }

func (m fakeLegacyMask) BeginHotplugMasks(ctx context.Context, parents []string) (context.Context, func() error, error) {
	if m.parents != nil {
		*m.parents = append([]string(nil), parents...)
	}
	return ctx, func() error { return nil }, nil
}

func legacyTestWrites(next http.Handler, reader Reader, manager *execution.Manager) http.Handler {
	return legacyWritesWithMask(next, reader, manager, nil, fakeLegacyMask{})
}

func legacyTestWritesWithConfirmations(next http.Handler, reader Reader, manager *execution.Manager, confirmations *RaidConfirmations) http.Handler {
	return legacyWritesWithMask(next, reader, manager, confirmations, fakeLegacyMask{})
}

var _ hotplug.Coordinator = fakeLegacyMask{}

func TestLegacyMaskParentUsesVerifiedInventory(t *testing.T) {
	r := legacyFixture()
	request := writeguard.Request{Targets: []writeguard.Target{{ID: "/dev/sdb", Mode: "erase"}}}
	parents, err := legacyMaskParents(r.s, request)
	if err != nil || len(parents) != 1 || parents[0] != "sdb" {
		t.Fatalf("parents=%v err=%v", parents, err)
	}
	request.Targets = append(request.Targets, writeguard.Target{ID: "/dev/sdc", Mode: "erase"})
	parents, err = legacyMaskParents(r.s, request)
	if err != nil || len(parents) != 2 || parents[0] != "sdb" || parents[1] != "sdc" {
		t.Fatalf("multi-device parents=%v err=%v", parents, err)
	}
	request.Targets[1].ID = "/dev/missing"
	if _, err := legacyMaskParents(r.s, request); err == nil {
		t.Fatal("missing target accepted")
	}
	if !legacyNeedsHotplugMask("raid/create") || !legacyNeedsHotplugMask("nas/disk/partition/format") || legacyNeedsHotplugMask("raid/delete") {
		t.Fatal("unexpected legacy mask scope")
	}
}
func callLegacy(t *testing.T, h http.Handler, path, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/cgi-bin/luci/istore/"+path, bytes.NewBufferString(body))
	req.Header.Set("Idempotency-Key", key)
	req = req.WithContext(inventory.WithWriteAccess(req.Context(), true))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
func TestLegacyWritesPreserveBodyResponseAndReplayAfterTopologyChange(t *testing.T) {
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	var calls atomic.Int32
	body := `{"level":"raid1","devicePaths":["/dev/sdb","/dev/sdc"]}`
	original := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data["level"] != "raid1" {
			t.Error(data, err)
		}
		w.Write([]byte(`{"success":0,"result":{"path":"/dev/md0"}}`))
	})
	var parents []string
	handler := legacyWritesWithMask(original, reader, manager, nil, fakeLegacyMask{parents: &parents})
	first := callLegacy(t, handler, "raid/create/", body, "legacy-same-key")
	if first.Body.String() != `{"success":0,"result":{"path":"/dev/md0"}}` || first.Header().Get("X-Storage-Task-ID") == "" {
		t.Fatal(first)
	}
	if len(parents) != 2 || parents[0] != "sdb" || parents[1] != "sdc" {
		t.Fatal("RAID member fence omitted", parents)
	}
	reader.s.Resources = nil // The first request intentionally changed the target.
	repeat := callLegacy(t, handler, "raid/create/", body, "legacy-same-key")
	if repeat.Body.String() != first.Body.String() || calls.Load() != 1 {
		t.Fatal(repeat.Body.String(), calls.Load())
	}
	conflict := callLegacy(t, handler, "raid/create/", `{"level":"raid5"}`, "legacy-same-key")
	if !bytes.Contains(conflict.Body.Bytes(), []byte("IDEMPOTENCY_CONFLICT")) {
		t.Fatal(conflict.Body.String())
	}
}
func TestLegacyGuardsEntireMultiDiskRequestBeforeFirstWrite(t *testing.T) {
	for _, path := range []string{"raid/create/", "u/smart/test/", "nas/disk/partition/format", "nas/disk/partition/mount"} {
		t.Run(path, func(t *testing.T) {
			reader := legacyFixture()
			reader.s.Resources[1].Protected = true
			manager := execution.New(reader, t.TempDir())
			called := false
			handler := legacyTestWrites(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }), reader, manager)
			body := `{"level":"raid1","devicePaths":["/dev/sdb","/dev/sdc"],"path":"/dev/sdc","home":"/missing","devicePath":"/missing"}`
			response := callLegacy(t, handler, path, body, "guard-test-123")
			if called || !bytes.Contains(response.Body.Bytes(), []byte(`"success":-1000`)) {
				t.Fatal(path, response.Body.String(), called)
			}
		})
	}
}
func TestLegacyReadDetailDoesNotCreateTaskOrGuard(t *testing.T) {
	reader := legacyFixture()
	reader.s.Resources = nil
	called := false
	manager := execution.New(reader, t.TempDir())
	handler := legacyTestWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.Write([]byte(`{}`)) }), reader, manager)
	callLegacy(t, handler, "raid/detail/", `{"path":"/dev/md0"}`, "read-detail-123")
	tasks, err := manager.List()
	if !called || err != nil || len(tasks) != 0 {
		t.Fatal(called, tasks, err)
	}
}

func arrayFixture() *legacyReader {
	r := legacyFixture()
	r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "array", Kind: "md", CurrentPath: "/dev/md0", Parents: []string{"/dev/sdb", "/dev/sdc"}, Identity: inventory.Identity{Key: "md:one", Reliable: true}, ReadState: inventory.Fresh, Revision: "array1", Mounts: []string{"/mnt/array"}, Details: map[string]string{"mdActivityState": "fresh", "mdSyncAction": "idle"}})
	return r
}
func TestLegacyDeleteBindsAllMembersAndMountPosition(t *testing.T) {
	good := `{"path":"/dev/md0","members":["/dev/sdb","/dev/sdc"],"mountPath":"/mnt/array"}`
	for _, body := range []string{good, `{"path":"/dev/md0","members":["/dev/sdb","/dev/system"],"mountPath":"/mnt/array"}`, `{"path":"/dev/md0","members":["/dev/sdb","/dev/sdc"],"mountPath":"/boot"}`} {
		r := arrayFixture()
		request, err := legacyRequest("raid/delete", []byte(body), r.s)
		if body == good {
			if err != nil || len(request.Targets) != 3 {
				t.Fatal(request, err)
			}
		} else if err == nil {
			t.Fatal("unconfirmed impact accepted", body)
		}
	}
	r := arrayFixture()
	r.s.Resources[1].Protected = true
	called := false
	handler := legacyTestWrites(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }), r, execution.New(r, t.TempDir()))
	callLegacy(t, handler, "raid/delete/", good, "delete-system-member")
	if called {
		t.Fatal("system member bypassed guard")
	}
}
func TestLegacyAutofixFindsUnassembledMembers(t *testing.T) {
	r := legacyFixture()
	for i := range r.s.Resources {
		r.s.Resources[i].Filesystem = "linux_raid_member"
	}
	request, err := legacyRequest("raid/autofix", []byte(`{}`), r.s)
	if err != nil || len(request.Targets) != 2 {
		t.Fatal(request, err)
	}
}
func TestLegacyMountCannotCoverSystemPosition(t *testing.T) {
	r := legacyFixture()
	for _, path := range []string{"/boot", "/overlay", "/etc/new", "/mnt/../boot"} {
		body, _ := json.Marshal(map[string]string{"path": "/dev/sdb", "mountPoint": path})
		if _, err := legacyRequest("nas/disk/partition/mount", body, r.s); err == nil {
			t.Fatal("unsafe destination accepted", path)
		}
	}
}

func TestStoragePathConfigAliasesShareHostLease(t *testing.T) {
	for _, path := range []string{"quickstart/set/", "u/quickstart/set/", "quickstart/delete/", "guide/global-folders/"} {
		t.Run(path, func(t *testing.T) {
			reader := legacyFixture()
			manager := execution.New(reader, t.TempDir())
			called := false
			handler := legacyTestWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.Write([]byte(`{"success":0}`)) }), reader, manager)
			result := callLegacy(t, handler, path, `{"key":"main_dir","values":["/mnt/new"]}`, "config-path-123")
			tasks, err := manager.List()
			if !called || err != nil || len(tasks) != 1 || result.Header().Get("X-Storage-Task-ID") == "" {
				t.Fatal(called, tasks, err)
			}
		})
	}
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	handler := legacyTestWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"success":0}`)) }), reader, manager)
	callLegacy(t, handler, "quickstart/set/", `{"key":"unrelated","values":["x"]}`, "other-config-123")
	tasks, _ := manager.List()
	if len(tasks) != 0 {
		t.Fatal("unrelated config entered storage")
	}
}
func TestMountDestinationRecheckedUnderFinalLock(t *testing.T) {
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	path := filepath.Join(t.TempDir(), "mount")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	reader.before = func(count int) {
		if count == 2 { // The final locked validation follows one coherent preflight.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/overlay", path); err != nil {
				t.Fatal(err)
			}
		}
	}
	called := false
	handler := legacyTestWrites(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }), reader, manager)
	body, _ := json.Marshal(map[string]string{"path": "/dev/sdb", "mountPoint": path})
	result := callLegacy(t, handler, "nas/disk/partition/mount", string(body), "mount-swap-target-123")
	if called || !bytes.Contains(result.Body.Bytes(), []byte("UNSAFE_MOUNT_TARGET")) {
		t.Fatal(called, result.Body.String())
	}
}

func TestRecoveryExistingRaidPartitionKeepsConfirmedNonEraseBranch(t *testing.T) {
	reader := arrayFixture()
	reader.s.Resources = append(reader.s.Resources, inventory.Resource{ID: "replacement", Kind: "disk", CurrentPath: "/dev/sdd", Identity: inventory.Identity{Key: "serial:replacement", Reliable: true}, ReadState: inventory.Fresh}, inventory.Resource{ID: "existing-part", Kind: "partition", CurrentPath: "/dev/sdd1", Parents: []string{"replacement"}, Filesystem: "linux_raid_member", Identity: inventory.Identity{Key: "part:replacement", Reliable: true}, ReadState: inventory.Fresh})
	request, err := legacyRequest("raid/recover", []byte(`{"path":"/dev/md0","memberPath":"/dev/sdd","checkRaidPartition":true}`), reader.s)
	if err != nil || request.Targets[1].Mode != "array" {
		t.Fatal(request, err)
	}
	var confirmed map[string]string
	json.Unmarshal(request.Parameters, &confirmed)
	if confirmed["existingRaidMember"] != "/dev/sdd" {
		t.Fatal("existing branch not committed")
	}
}

func TestReconciledCrashCannotReplayPriorSuccess(t *testing.T) {
	reader := legacyFixture()
	dir := t.TempDir()
	manager := execution.New(reader, dir)
	calls := 0
	handler := legacyTestWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write([]byte(`{"success":0,"result":{}}`)) }), reader, manager)
	body := `{"level":"raid1","devicePaths":["/dev/sdb","/dev/sdc"]}`
	first := callLegacy(t, handler, "raid/create/", body, "crash-replay-success")
	id := first.Header().Get("X-Storage-Task-ID")
	record, err := manager.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	record.State = "running"
	raw, _ := json.Marshal(record)
	if err = os.WriteFile(filepath.Join(dir, id+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Reconcile(context.Background(), id, false, true); err != nil {
		t.Fatal(err)
	}
	repeat := callLegacy(t, handler, "raid/create/", body, "crash-replay-success")
	var response struct {
		Success int `json:"success"`
	}
	if err = json.Unmarshal(repeat.Body.Bytes(), &response); err != nil || response.Success == 0 || calls != 1 {
		t.Fatal(repeat.Body.String(), calls, err)
	}
}

func TestLegacyFormatCannotBypassUnknownFilesystemUUIDProtection(t *testing.T) {
	reader := legacyFixture()
	reader.s.Resources = append(reader.s.Resources, inventory.Resource{ID: "filesystem:unknown", Kind: "filesystem", Filesystem: "ext4", Parents: []string{"/dev/sdb"}, CurrentPath: "/dev/sdb", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "unknown-fs", Reliable: true}})
	manager := execution.New(reader, t.TempDir())
	var calls atomic.Int32
	handler := legacyTestWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write([]byte(`{"success":0}`)) }), reader, manager)
	response := callLegacy(t, handler, "nas/disk/partition/format", `{"path":"/dev/sdb","mountPoint":"/mnt/new"}`, "legacy-unknown-fs")
	if !bytes.Contains(response.Body.Bytes(), []byte("FILESYSTEM_IDENTITY_UNKNOWN")) || calls.Load() != 0 {
		t.Fatal(response.Body.String(), calls.Load())
	}
}

func TestLegacyDockerTransferCannotBypassPlanWithForceOrOverwrite(t *testing.T) {
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	var calls atomic.Int32
	handler := legacyTestWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }), reader, manager)
	for _, body := range []string{`{"path":"/mnt/new/docker"}`, `{"path":"/mnt/new/docker","force":true,"overwriteDir":true}`, `{"path":"/mnt/new/docker","force":true,"overwriteDir":false}`} {
		response := callLegacy(t, handler, "guide/docker/transfer/", body, "legacy-docker-rejected")
		if !bytes.Contains(response.Body.Bytes(), []byte("DOCKER_MIGRATION_PLAN_REQUIRED")) {
			t.Fatal(response.Body.String())
		}
	}
	if calls.Load() != 0 || reader.calls != 0 {
		t.Fatal("legacy handler or provider ran", calls.Load(), reader.calls)
	}
}
