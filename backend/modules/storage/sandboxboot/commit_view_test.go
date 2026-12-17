package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitViewPreservesCurrentFullConfigWithoutResetEqualityOrUnverifiedRuntime(t *testing.T) {
	for _, mode := range []string{"current-different", "base-fallback", "current-runtime-changed", "registry-changed", "malformed", "current-link", "startup-disabled"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			paths := []string{filepath.Join(dir, "current"), filepath.Join(dir, "base"), filepath.Join(dir, "rom")}
			var fds []*os.File
			for _, p := range paths {
				if e := os.MkdirAll(filepath.Join(p, "etc/config"), 0755); e != nil {
					t.Fatal(e)
				}
				f, e := os.Open(p)
				if e != nil {
					t.Fatal(e)
				}
				defer f.Close()
				fds = append(fds, f)
			}
			baseFile := filepath.Join(paths[1], "etc/config/fstab")
			source := filepath.Join(paths[0], "etc/config/fstab")
			baseRaw := []byte(mountFixture)
			currentRaw := append(append([]byte{}, baseRaw...), []byte("# independently configured current system\n")...)
			if e := os.WriteFile(baseFile, baseRaw, 0600); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(source, currentRaw, 0600); e != nil {
				t.Fatal(e)
			}
			expected := RuntimeIdentity{Protocol: RuntimeProtocol}
			items := []struct {
				path string
				hash *string
				mode os.FileMode
			}{
				{"usr/sbin/quickstart", &expected.BackendSHA256, 0700},
				{"usr/libexec/quickstart-storage-guard", &expected.GuardSHA256, 0700},
				{"etc/init.d/quickstart", &expected.ServiceSHA256, 0700},
				{"www/luci-static/quickstart/index.js", &expected.WebSHA256, 0600},
			}
			for _, item := range items {
				raw := []byte("trusted-runtime:" + item.path)
				sum := sha256.Sum256(raw)
				*item.hash = hex.EncodeToString(sum[:])
				p := filepath.Join(paths[2], item.path)
				if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(p, raw, item.mode); e != nil {
					t.Fatal(e)
				}
			}
			startup := filepath.Join(paths[2], "etc/rc.d/S99quickstart")
			if e := os.MkdirAll(filepath.Dir(startup), 0755); e != nil {
				t.Fatal(e)
			}
			if e := os.Symlink("../init.d/quickstart", startup); e != nil {
				t.Fatal(e)
			}
			_, root, registry := proofFixture()
			switch mode {
			case "base-fallback":
				os.Remove(source)
				currentRaw = baseRaw
			case "current-runtime-changed":
				p := filepath.Join(paths[0], items[0].path)
				os.MkdirAll(filepath.Dir(p), 0755)
				os.WriteFile(p, []byte("different runtime"), 0700)
			case "registry-changed":
				// A managed independent mount must remain represented exactly.
				for i := range registry.Volumes {
					if registry.Volumes[i].UUID != root.Volume.UUID {
						registry.Volumes[i].MountPoint = "/mnt/other"
						registry.Volumes[i].AutoMount = true
					}
				}
				currentRaw = []byte(strings.ReplaceAll(mountFixture, "peer-uuid", "another-uuid"))
				os.WriteFile(source, currentRaw, 0600)
			case "malformed":
				os.WriteFile(source, []byte("option target 'unowned'\n"), 0600)
			case "current-link":
				os.Remove(source)
				os.Symlink(baseFile, source)
			case "startup-disabled":
				os.Remove(startup)
			}
			if mode == "registry-changed" {
				// proofFixture can contain only the root, so explicitly add a peer.
				registry.Volumes = append(registry.Volumes, registry.Volumes[0])
				v := &registry.Volumes[len(registry.Volumes)-1]
				v.ID = "peer"
				v.UUID = "peer-lv"
				v.Purpose = "generic"
				v.State = "ready"
				v.FSUUID = "peer-uuid"
				v.MountPoint = "/mnt/data"
				v.AutoMount = true
			}
			got, e := inspectCommitView(context.Background(), root, registry, expected, fds[0], fds[1], fds[2])
			allowed := mode == "current-different" || mode == "base-fallback"
			if (e == nil) != allowed {
				t.Fatal(mode, e)
			}
			if allowed {
				baseDigest, be := inspectCommitView(context.Background(), root, registry, expected, nil, fds[1], fds[2])
				baseSum := sha256.Sum256(baseRaw)
				if be != nil || baseDigest != hex.EncodeToString(baseSum[:]) {
					t.Fatal("base readback used current upper", be)
				}
				sum := sha256.Sum256(currentRaw)
				if got != hex.EncodeToString(sum[:]) {
					t.Fatal("not complete current bytes")
				}
			}
			after, e := os.ReadFile(baseFile)
			if e != nil || string(after) != string(baseRaw) {
				t.Fatal("qualification changed base", e)
			}
		})
	}
}
