package recovery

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
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

func TestNativeHistoricalRootPointRuntimeReadOnly(t *testing.T) {
	if os.Getenv("QS_NATIVE_ROOT_RUNTIME") != "retained-b-v2-20261201-r1" {
		t.Skip("fixed retained B readonly opt-in required")
	}
	read := func(p string) []byte {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	if os.Geteuid() != 0 || strings.TrimSpace(string(read("/sys/class/dmi/id/product_serial"))) != "QS-M4-RESTORE-V2-20261201" || strings.TrimSpace(string(read("/proc/sys/kernel/random/boot_id"))) != "f932dad9-2afb-47d2-97db-28c032ff7bde" {
		t.Fatal("dedicated VM/boot fence")
	}
	root, _, e := (ownership.SandboxStore{}).Load()
	if e != nil || root == nil || root.Volume.UUID != "syuK1e-E38R-fQkE-FldB-7P34-5vYv-p5A9O2" || root.Volume.FSUUID != "f535d239-e012-42f5-9c50-a857fba6bc1f" {
		t.Fatal("original root fence", e)
	}
	before := read(ownership.RootRecoveryPath)
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	n := NewRootSystemPoints(reader, freeze.Native{})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	proof := map[string]any{"scope": "readonly retained snapshot B; no restore/apply/task changes", "pointId": "6d3f46e827a8f0fa800b7f80c833178d"}
	probe := func(ctx context.Context) error {
		st, _, e := n.load()
		if e != nil {
			return e
		}
		var selected *SystemPoint
		for i := range st.Records {
			if st.Records[i].Point.ID == proof["pointId"] {
				selected = &st.Records[i]
			}
		}
		if selected == nil || len(st.Records) != 4 || selected.Point.State != "available" || selected.Restoration != nil || selected.Deletion != nil {
			return errors.New("original retained B required")
		}
		s, e := (lvm.Native{Reader: reader}).OpenRootRecovery(ctx, *root, func(ctx context.Context) error { _, e := sandboxboot.Observe(ctx, *root); return e }, freeze.Native{})
		if e != nil {
			return e
		}
		defer s.Close()
		return s.WithReadOnlyPoint(ctx, selected.Point.ID, selected.SnapshotUUID, func(file *os.File, point inventory.Resource) (result error) {
			dir, e := os.MkdirTemp("/tmp", "qs-f3g-b-readonly-")
			if e != nil {
				return e
			}
			defer os.Remove(dir)
			target := filepath.Join(dir, "view")
			if e = os.Mkdir(target, 0700); e != nil {
				return e
			}
			defer os.Remove(target)
			if e = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", file.Fd()), target, "ext4", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, "noload"); e != nil {
				return e
			}
			defer func() { result = errors.Join(result, unix.Unmount(target, 0)) }()
			mounted, e := appmount.Open(target, false)
			if e != nil {
				return e
			}
			defer mounted.Close()
			location, e := appmount.Location(mounted)
			var stat unix.Statfs_t
			if e != nil || unix.Fstatfs(int(mounted.Fd()), &stat) != nil || stat.Type != unix.EXT4_SUPER_MAGIC || stat.Flags&unix.ST_RDONLY == 0 || location.Device != point.Details["majorMinor"] {
				return errors.New("readonly snapshot mount identity")
			}
			for _, name := range []string{"usr/sbin/quickstart", "usr/libexec/quickstart-storage-guard"} {
				parent, e := appmount.Open(filepath.Join(target, "upper", filepath.Dir(name)), false)
				if os.IsNotExist(e) {
					proof[name] = map[string]any{"upperOverride": false}
					continue
				}
				if e != nil {
					return e
				}
				fd, e := unix.Openat(int(parent.Fd()), filepath.Base(name), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
				parent.Close()
				if e == unix.ENOENT {
					proof[name] = map[string]any{"upperOverride": false}
					continue
				}
				if e != nil {
					return e
				}
				f := os.NewFile(uintptr(fd), name)
				info, e := f.Stat()
				if e != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
					f.Close()
					return errors.New("historical runtime file identity")
				}
				h := sha256.New()
				_, e = io.Copy(h, f)
				f.Close()
				if e != nil {
					return e
				}
				current := sha256.Sum256(read("/" + name))
				proof[name] = map[string]any{"upperOverride": true, "snapshotSHA256": hex.EncodeToString(h.Sum(nil)), "matchesCurrent": hex.EncodeToString(h.Sum(nil)) == hex.EncodeToString(current[:])}
			}
			return nil
		})
	}
	for {
		invoked := false
		e = m.WithHostLease(ctx, func(ctx context.Context) error { invoked = true; return probe(ctx) })
		if invoked || !errors.Is(e, execution.ErrBusy) || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
	if e != nil {
		t.Fatal(e)
	}
	if string(before) != string(read(ownership.RootRecoveryPath)) {
		t.Fatal("readonly probe changed point journal")
	}
	proof["pointJournalUnchanged"] = true
	b, _ := json.Marshal(proof)
	t.Log(string(b))
}
