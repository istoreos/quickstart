package recovery

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func TestRuntimeCaptureRequiresInstalledSelfTrustedFilesAndActualStartup(t *testing.T) {
	for _, change := range []string{"valid", "backend replaced", "guard absent", "service not executable", "web symlink", "startup disabled", "other startup target", "writable backend", "writable web", "writable web parent"} {
		t.Run(change, func(t *testing.T) {
			dir, e := os.MkdirTemp("/dev/shm", "qs-root-runtime-")
			if e != nil {
				t.Fatal(e)
			}
			defer os.RemoveAll(dir)
			p := rootRuntimePaths{backend: filepath.Join(dir, "backend"), self: filepath.Join(dir, "self"), guard: filepath.Join(dir, "guard"), service: filepath.Join(dir, "service"), web: filepath.Join(dir, "web"), startup: filepath.Join(dir, "startup")}
			for _, file := range []string{p.backend, p.self, p.guard, p.service, p.web} {
				if e = os.WriteFile(file, []byte("current trusted binary"), 0700); e != nil {
					t.Fatal(e)
				}
			}
			if e = os.Mkdir(p.startup, 0700); e != nil {
				t.Fatal(e)
			}
			link := filepath.Join(p.startup, "S99quickstart")
			if e = os.Symlink("../init.d/quickstart", link); e != nil {
				t.Fatal(e)
			}
			switch change {
			case "backend replaced":
				e = os.WriteFile(p.self, []byte("old running binary"), 0700)
			case "guard absent":
				e = os.Remove(p.guard)
			case "service not executable":
				e = os.Chmod(p.service, 0600)
			case "web symlink":
				e = os.Remove(p.web)
				if e == nil {
					e = os.Symlink(p.backend, p.web)
				}
			case "startup disabled":
				e = os.Remove(link)
			case "other startup target":
				e = os.Remove(link)
				if e == nil {
					e = os.Symlink("../init.d/other", link)
				}
			case "writable backend":
				e = os.Chmod(p.backend, 0720)
			case "writable web":
				e = os.Chmod(p.web, 0664)
			case "writable web parent":
				parent := filepath.Join(dir, "web-assets")
				e = os.Mkdir(parent, 0700)
				if e == nil {
					e = os.Rename(p.web, filepath.Join(parent, "web"))
					p.web = filepath.Join(parent, "web")
				}
				if e == nil {
					e = os.Chmod(parent, 0775)
				}
			}
			if e != nil {
				t.Fatal(e)
			}
			r, e := captureRootRuntime(p)
			if (e == nil) != (change == "valid") {
				t.Fatal(change, e)
			}
			if e == nil && (r.Protocol != rootRuntimeProtocol || len(r.BackendSHA256) != 64 || len(r.WebSHA256) != 64) {
				t.Fatal(r)
			}
		})
	}
}

func TestHistoricalPointCannotBorrowCurrentRuntimeQualification(t *testing.T) {
	records, root, snapshot := rootPointListFixture()
	records[0].Runtime = nil
	points := projectRootPoints(context.Background(), root.Volume.ID, records, root, snapshot, nil, func(context.Context, ownership.SandboxRoot) (sandboxboot.BaseIdentity, error) {
		return records[0].Root.Base, nil
	})
	if points[0].State != "unknown" || points[0].Reason != rootRuntimeUnverified || points[1].State != "available" {
		t.Fatal(points)
	}
	if records[0].Point.State != "available" || records[0].Runtime != nil {
		t.Fatal("display read changed historical creation")
	}
	dir, e := os.MkdirTemp("/dev/shm", "qs-root-runtime-history-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	n := NewRootSystemPoints(nil, freeze.Native{})
	n.Path = filepath.Join(dir, "points.json")
	historical := records[0]
	if e = n.save(historical); e != nil {
		t.Fatal(e)
	}
	historical.Runtime = records[1].Runtime
	if e = n.save(historical); e == nil {
		t.Fatal("historical point adopted current runtime proof")
	}
	known := records[1]
	if e = n.save(known); e != nil {
		t.Fatal(e)
	}
	proof := *known.Runtime
	proof.BackendSHA256 = strings.Repeat("f", 64)
	known.Runtime = &proof
	if e = n.save(known); e == nil {
		t.Fatal("historical runtime proof rebound")
	}
	known.Runtime = nil
	if e = n.save(known); e == nil {
		t.Fatal("runtime proof removed")
	}
}
