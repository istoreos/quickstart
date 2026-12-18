package sandboxapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestInitializerCannotRunWithoutAdmittedOwningLease(t *testing.T) {
	called := false
	err := (Native{}).Initialize(context.Background(), ownership.SandboxRoot{}, true, func(context.Context) error { called = true; return nil })
	if err == nil || !strings.Contains(err.Error(), "ADMITTED_TASK_REQUIRED") || called {
		t.Fatal(err, called)
	}
}

func TestRootUpperAllowsNativeUnprivilegedServicesWithoutChangingFiles(t *testing.T) {
	for _, partial := range []bool{false, true} {
		dir, err := os.MkdirTemp("/tmp", "quickstart-root-mode-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		if partial {
			if err = os.Mkdir(filepath.Join(dir, "upper"), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "upper", "sentinel"), []byte("preserve existing contents"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		file, err := appmount.Open(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = prepareDirectories(file); err != nil {
			t.Fatal(err)
		}
		file.Close()
		upper, err := os.Stat(filepath.Join(dir, "upper"))
		if err != nil || upper.Mode().Perm() != 0755 {
			t.Fatalf("native root traversal requires 0755, got %v: %v", upper.Mode(), err)
		}
		work, err := os.Stat(filepath.Join(dir, "work"))
		if err != nil || work.Mode().Perm() != 0700 {
			t.Fatal("work directory must stay private", err)
		}
		if partial {
			raw, err := os.ReadFile(filepath.Join(dir, "upper", "sentinel"))
			if err != nil || string(raw) != "preserve existing contents" {
				t.Fatal("existing file changed", err)
			}
		}
	}
}
func TestNewFilesystemMarkerNeverAdoptsUnrecognizedFiles(t *testing.T) {
	for _, name := range []string{"empty", "empty-lost-found", "user-file", "user-upper", "lost-file"} {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "quickstart-root-contents-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			switch name {
			case "empty-lost-found":
				err = os.Mkdir(filepath.Join(dir, "lost+found"), 0700)
			case "user-file":
				err = os.WriteFile(filepath.Join(dir, "sentinel"), []byte("retain"), 0600)
			case "user-upper":
				err = os.Mkdir(filepath.Join(dir, "upper"), 0700)
			case "lost-file":
				if err = os.Mkdir(filepath.Join(dir, "lost+found"), 0700); err == nil {
					err = os.WriteFile(filepath.Join(dir, "lost+found", "recovered"), []byte("retain"), 0600)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			err = emptyNewFilesystem(file)
			valid := name == "empty" || name == "empty-lost-found"
			if (err == nil) != valid {
				t.Fatal(name, err)
			}
			if name == "user-file" {
				raw, err := os.ReadFile(filepath.Join(dir, "sentinel"))
				if err != nil || string(raw) != "retain" {
					t.Fatal("sentinel changed", err)
				}
			}
		})
	}
}
