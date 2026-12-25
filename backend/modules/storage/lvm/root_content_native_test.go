package lvm

// Explicit, fixed disposable VM test only. This fixture grants no production
// entry point, root restore capability or arbitrary path option.
import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

const copyProbeDir = "/overlay/upper/etc/quickstart/storage/m4f-content-copy-r1"
const copyProbeVG = "qs_m4f_merge_probe_r1"
const copyProbeVGUUID = "9WPYe5-Nq25-4OWD-Rgbe-BjRK-upfq-e1QWc3"
const copyProbePoolUUID = "L3oKuZ-BUWc-30zy-c9Cr-ZfWe-aJc4-VbQPpn"

type interruptCopyTarget struct {
	*os.File
	count int
}

func (f *interruptCopyTarget) WriteAt(p []byte, off int64) (int, error) {
	if f.count > 0 {
		return 0, errors.New("LAB_INJECTED_WRITE_INTERRUPTION")
	}
	n, e := f.File.WriteAt(p, off)
	f.count++
	return n, e
}

func TestNativeRootContentCopy(t *testing.T) {
	mode := os.Getenv("QS_ROOT_CONTENT_NATIVE")
	if mode == "" {
		t.Skip("fixed dedicated VM opt-in required")
	}
	if mode != "first" && mode != "second" && mode != "interrupt" {
		t.Fatal("unknown fixture mode")
	}
	text := func(p string) string {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(b))
	}
	if os.Geteuid() != 0 || text("/sys/class/dmi/id/product_serial") != "QS-M4-RESTORE-20261201" || text("/proc/sys/kernel/random/boot_id") != "55d915ce-7827-4d6e-ab0b-9630c20b3f8b" || text("/sys/class/block/sdb/size") != "524288" || text(copyProbeDir+"/owner") != "quickstart-disposable-content-copy-r1" {
		t.Fatal("fixture fence rejected")
	}
	// The launcher retains the canonical writer lock throughout native commands
	// and test invocations. Never open a second description of that lock here.
	lock := os.NewFile(9, "inherited writer lock")
	li, e := lock.Stat()
	if e != nil {
		t.Fatal(e)
	}
	canonical, e := os.Stat("/overlay/upper/etc/quickstart/storage/tasks/writer.lock")
	if e != nil || !os.SameFile(li, canonical) {
		t.Fatal("canonical inherited lock required")
	}
	if e = unix.Flock(9, unix.LOCK_EX|unix.LOCK_NB); e != nil {
		t.Fatal(e)
	}
	var saved struct {
		Report []struct {
			LV []map[string]string `json:"lv"`
		} `json:"report"`
	}
	raw, e := os.ReadFile(copyProbeDir + "/metadata-before.json")
	if e != nil || json.Unmarshal(raw, &saved) != nil || len(saved.Report) != 1 {
		t.Fatal("fixture binding missing")
	}
	expected := map[string]string{}
	for _, lv := range saved.Report[0].LV {
		if lv["vg_uuid"] != copyProbeVGUUID {
			t.Fatal("VG changed")
		}
		expected[lv["lv_name"]] = lv["lv_uuid"]
	}
	sourceName := "copy_point_a_r1"
	if mode == "second" {
		sourceName = "copy_point_b_r1"
	}
	reader := inventory.New(inventory.SystemHost{})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	find := func(name string) inventory.Resource {
		s := reader.Snapshot(ctx, true)
		var found inventory.Resource
		count := 0
		for _, r := range s.Resources {
			if r.Kind == "lv" && r.Name == name && r.Details["vgUUID"] == copyProbeVGUUID {
				found = r
				count++
			}
		}
		if count != 1 || expected[name] == "" || found.Identity.UUID != expected[name] || found.ReadState != inventory.Fresh || len(found.Mounts) > 0 || len(found.Consumers) > 0 {
			t.Fatalf("fixture LV changed or busy: %s %+v", name, found)
		}
		if found.Details["pool_lv"] != "pool" || found.Details["segtype"] != "thin" {
			t.Fatal("wrong pool")
		}
		return found
	}
	origin, point := find("copy_origin_r1"), find(sourceName)
	if !point.ReadOnly || point.Details["origin"] != "copy_origin_r1" || origin.ReadOnly || origin.Identity.UUID == point.Identity.UUID {
		t.Fatal("point origin/read-only mismatch")
	}
	open := func(r inventory.Resource, flags int) *os.File {
		p, e := filepath.EvalSymlinks(r.CurrentPath)
		if e != nil {
			t.Fatal(e)
		}
		fd, e := unix.Open(p, flags|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			t.Fatal(e)
		}
		f := os.NewFile(uintptr(fd), p)
		if e = sourceGeometry(f, r); e != nil {
			f.Close()
			t.Fatal(e)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	source, target := open(point, unix.O_RDONLY), open(origin, unix.O_RDWR)
	ro, e := unix.IoctlGetInt(int(source.Fd()), unix.BLKROGET)
	if e != nil || ro != 1 {
		t.Fatal("source not kernel read-only")
	}
	admit := func(ctx context.Context, remaining uint64) error {
		for _, r := range []inventory.Resource{find("copy_origin_r1"), find(sourceName)} {
			f := target
			if r.Identity.UUID == point.Identity.UUID {
				f = source
			}
			if e := sourceGeometry(f, r); e != nil {
				return e
			}
		}
		snap := reader.Snapshot(ctx, true)
		var pool inventory.Resource
		count := 0
		for _, r := range snap.Resources {
			if r.Kind == "thin-pool" && r.Identity.UUID == copyProbePoolUUID && r.Details["vgUUID"] == copyProbeVGUUID {
				pool = r
				count++
			}
		}
		if count != 1 {
			return errors.New("fixture pool unknown")
		}
		return RootWriteHeadroom(pool, remaining)
	}
	var state struct {
		Version int           `json:"version"`
		Mode    string        `json:"mode"`
		Phase   string        `json:"phase"`
		Stats   rootCopyStats `json:"stats"`
	}
	store := statefile.Store{Path: copyProbeDir + "/copy-" + mode + ".json", Limit: 16384}
	prior, e := store.Load(&state)
	if e != nil || prior != nil {
		t.Fatal("do not replay an existing copy intent", e)
	}
	phase := func(p string, stats rootCopyStats) error {
		state.Version = 1
		state.Mode = mode
		state.Phase = p
		state.Stats = stats
		var err error
		prior, err = store.Save(state, prior)
		return err
	}
	var destination rootCopyTarget = target
	if mode == "interrupt" {
		destination = &interruptCopyTarget{File: target}
	}
	stats, copyErr := copyRootContent(ctx, source, destination, 16*1024*1024, rootCopyHooks{Admit: admit, Phase: phase})
	if mode == "interrupt" {
		if copyErr == nil || !strings.Contains(copyErr.Error(), "LAB_INJECTED_WRITE_INTERRUPTION") || state.Phase != "writing" || stats.WrittenBytes != rootCopyChunk || stats.VerifiedBytes != 0 {
			t.Fatalf("interruption not preserved: %+v %s %v", stats, state.Phase, copyErr)
		}
	} else if copyErr != nil || state.Phase != "verified" || stats.VerifiedBytes != stats.Bytes {
		t.Fatalf("copy not verified: %+v %s %v", stats, state.Phase, copyErr)
	}
	// Output includes only counters and opaque content digest, never file contents.
	result := struct {
		Mode  string
		Stats rootCopyStats
		Phase string
		Error string
	}{mode, stats, state.Phase, ""}
	if copyErr != nil {
		result.Error = copyErr.Error()
	}
	b, _ := json.Marshal(result)
	t.Log(string(b))
}
