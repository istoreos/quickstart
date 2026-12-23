package sandboxboot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func firmwareFixture(t *testing.T) (string, Firmware) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "quickstart-firmware-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := Firmware{1, ownership.SandboxProtocol, "6.6.test", map[string]string{}}
	for _, path := range firmwareFiles {
		target := filepath.Join(dir, path)
		if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		raw := []byte("immutable " + path)
		if err = os.WriteFile(target, raw, 0755); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		f.Files[path] = hex.EncodeToString(sum[:])
	}
	manifest := filepath.Join(dir, ManifestPath)
	os.MkdirAll(filepath.Dir(manifest), 0755)
	raw, _ := json.Marshal(f)
	if err = os.WriteFile(manifest, raw, 0644); err != nil {
		t.Fatal(err)
	}
	return dir, f
}
func TestFirmwareAuditRejectsMutableMissingOrChangedDependencies(t *testing.T) {
	for _, change := range []string{"valid", "changed-script", "missing-thin", "symlink-guard", "writable-dependency", "wrong-kernel", "extra-file", "unknown-field", "trailing-json"} {
		t.Run(change, func(t *testing.T) {
			dir, f := firmwareFixture(t)
			kernel := f.Kernel
			manifest := filepath.Join(dir, ManifestPath)
			switch change {
			case "changed-script":
				os.WriteFile(filepath.Join(dir, firmwareFiles[0]), []byte("changed"), 0755)
			case "missing-thin":
				os.Remove(filepath.Join(dir, firmwareFiles[2]))
			case "symlink-guard":
				os.Remove(filepath.Join(dir, GuardPath))
				os.Symlink("/bin/true", filepath.Join(dir, GuardPath))
			case "writable-dependency":
				os.Chmod(filepath.Join(dir, GuardPath), 0775)
			case "wrong-kernel":
				kernel = "6.6.other"
			case "extra-file":
				f.Files["/bin/sh"] = strings.Repeat("a", 64)
				raw, _ := json.Marshal(f)
				os.WriteFile(manifest, raw, 0444)
			case "unknown-field":
				raw, _ := os.ReadFile(manifest)
				raw = append(raw[:len(raw)-1], []byte(`,"ready":true}`)...)
				os.WriteFile(manifest, raw, 0444)
			case "trailing-json":
				raw, _ := os.ReadFile(manifest)
				os.WriteFile(manifest, append(raw, []byte(`{}`)...), 0444)
			}
			got, err := auditFiles(dir, kernel)
			if (err == nil) != (change == "valid") {
				t.Fatalf("%s: %v", change, err)
			}
			if err == nil && got.ID() != f.ID() {
				t.Fatal("unstable manifest identity")
			}
		})
	}
}

func TestSingleBinaryFirmwareAudit(t *testing.T) {
	for _, version := range []int{6, 7} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			dir, f := firmwareFixture(t)
			f.Version = version
			f.Files[BackendPath] = f.Files[GuardPath]
			delete(f.Files, GuardPath)
			if err := os.Rename(filepath.Join(dir, GuardPath), filepath.Join(dir, BackendPath)); err != nil {
				t.Fatal(err)
			}
			if err := f.Validate(); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ManifestPath), raw, 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := auditFiles(dir, f.Kernel); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/bin/true", filepath.Join(dir, GuardPath)); err != nil {
				t.Fatal(err)
			}
			if _, err := auditFiles(dir, f.Kernel); err != nil {
				t.Fatal("single-binary audit followed obsolete guard path:", err)
			}
		})
	}
}

func TestSingleBinaryRuntimeIdentityValidation(t *testing.T) {
	hash := strings.Repeat("a", 64)
	r := RuntimeIdentity{Protocol: RuntimeProtocolV2, BackendSHA256: hash, ServiceSHA256: hash, WebSHA256: hash}
	if !r.Valid() {
		t.Fatal("v2 single-binary runtime rejected")
	}
	r.GuardSHA256 = hash
	if r.Valid() {
		t.Fatal("v2 accepted an independent guard hash")
	}
}
func TestMarkerBindsVolumeNotTaskAndRejectsForeignVolume(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-root-marker-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	r := ownership.SandboxRoot{Pool: ownership.Pool{ID: "pool", VGUUID: "vg"}, Volume: ownership.Volume{UUID: "lv", FSUUID: "fs"}}
	if err = WriteMarker(dir, r); err != nil {
		t.Fatal(err)
	}
	r.TaskID = "later-maintenance-task"
	if err = CheckMarker(dir, r); err != nil {
		t.Fatal(err)
	}
	r.Volume.UUID = "other"
	if CheckMarker(dir, r) == nil || WriteMarker(dir, r) == nil {
		t.Fatal("foreign marker adopted")
	}
}
