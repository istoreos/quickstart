package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const mountFixture = "config global\n option anon_mount '0'\nconfig mount 'data'\n option uuid 'peer-uuid'\n option target '/mnt/data'\n option enabled '1'\n option options 'rw,noatime'\n"

func TestResetMountConfigUsesCompleteActualViewAndNeverRewritesEitherSide(t *testing.T) {
	for _, mode := range []string{"same", "current-fallback", "rom-fallback", "opaque-complete", "target", "enabled", "global", "unprojected-option", "comment-only", "registry-target", "registry-auto", "duplicate-uuid", "missing-current", "missing-base", "malformed", "fifo", "leaf-link", "parent-link", "writable-parent", "opaque-missing", "metacopy", "unknown-opaque"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			paths := []string{filepath.Join(dir, "current"), filepath.Join(dir, "base"), filepath.Join(dir, "rom")}
			layers := []baseViewLayer{}
			for i, path := range paths {
				if err := os.MkdirAll(filepath.Join(path, "etc/config"), 0755); err != nil {
					t.Fatal(err)
				}
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				layers = append(layers, baseViewLayer{f, i != 2})
			}
			currentFile, baseFile, romFile := filepath.Join(paths[0], "etc/config/fstab"), filepath.Join(paths[1], "etc/config/fstab"), filepath.Join(paths[2], "etc/config/fstab")
			os.WriteFile(currentFile, []byte(mountFixture), 0600)
			os.WriteFile(baseFile, []byte(mountFixture), 0600)
			_, root, registry := proofFixture()
			peer := ownership.Volume{ID: "peer", UUID: "peer-lv", Purpose: "generic", State: "ready", FSUUID: "peer-uuid", MountPoint: "/mnt/data", AutoMount: true}
			registry.Volumes = append(registry.Volumes, peer)
			switch mode {
			case "current-fallback":
				os.Remove(currentFile)
			case "rom-fallback":
				os.Remove(currentFile)
				os.Rename(baseFile, romFile)
				os.Chmod(filepath.Join(paths[2], "etc/config"), 0775)
			case "target", "enabled", "global":
				value := mountFixture
				if mode == "target" {
					value = strings.ReplaceAll(value, "/mnt/data", "/mnt/other")
				}
				if mode == "enabled" {
					value = strings.ReplaceAll(value, "enabled '1'", "enabled '0'")
				}
				if mode == "global" {
					value = strings.ReplaceAll(value, "anon_mount '0'", "anon_mount '1'")
				}
				os.WriteFile(currentFile, []byte(value), 0600)
			case "unprojected-option":
				os.WriteFile(currentFile, []byte(mountFixture+" option username 'private-fixture-value'\n"), 0600)
			case "comment-only":
				os.WriteFile(currentFile, []byte(mountFixture+"# separately edited file\n"), 0600)
			case "registry-target":
				registry.Volumes[len(registry.Volumes)-1].MountPoint = "/mnt/other"
			case "registry-auto":
				registry.Volumes[len(registry.Volumes)-1].AutoMount = false
			case "duplicate-uuid":
				value := mountFixture + "config mount 'duplicate'\n option uuid 'peer-uuid'\n option target '/mnt/data'\n option enabled '1'\n"
				os.WriteFile(currentFile, []byte(value), 0600)
				os.WriteFile(baseFile, []byte(value), 0600)
			case "missing-current":
				os.Remove(currentFile)
				if err := unix.Setxattr(paths[0], "user.overlay.opaque", []byte("y"), 0); err != nil {
					t.Fatal(err)
				}
			case "missing-base":
				os.Remove(baseFile)
			case "malformed":
				os.WriteFile(currentFile, []byte("option target 'private-fixture-value'\n"), 0600)
			case "fifo":
				os.Remove(currentFile)
				if err := unix.Mkfifo(currentFile, 0600); err != nil {
					t.Fatal(err)
				}
			case "leaf-link":
				os.Remove(currentFile)
				os.Symlink(baseFile, currentFile)
			case "parent-link":
				os.RemoveAll(filepath.Join(paths[0], "etc/config"))
				os.Symlink(filepath.Join(paths[1], "etc/config"), filepath.Join(paths[0], "etc/config"))
			case "writable-parent":
				os.Chmod(filepath.Join(paths[0], "etc/config"), 0775)
			case "opaque-complete", "opaque-missing", "unknown-opaque":
				value := "y"
				if mode == "unknown-opaque" {
					value = "x"
				}
				if err := unix.Setxattr(filepath.Join(paths[0], "etc"), "user.overlay.opaque", []byte(value), 0); err != nil {
					t.Fatal(err)
				}
				if mode == "opaque-missing" {
					os.Remove(currentFile)
				}
			case "metacopy":
				if err := unix.Setxattr(currentFile, "user.overlay.metacopy", []byte("y"), 0); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(baseFile)
			proof, err := compareResetMountConfig(context.Background(), layers, layers[1:], root, registry)
			allowed := mode == "same" || mode == "current-fallback" || mode == "rom-fallback" || mode == "opaque-complete"
			if (err == nil) != allowed {
				t.Fatal(mode, err)
			}
			if allowed {
				digest := sha256.Sum256([]byte(mountFixture))
				if !proof.Valid() || proof.SHA256 != hex.EncodeToString(digest[:]) {
					t.Fatal(proof)
				}
			} else if err == nil || strings.Contains(err.Error(), "private-fixture-value") {
				t.Fatal("unknown config leaked values or granted reset", err)
			}
			after, _ := os.ReadFile(baseFile)
			if string(before) != string(after) {
				t.Fatal("qualification rewrote base configuration")
			}
		})
	}
}

func TestResetMountConfigCancellationAndRootVolumeExemption(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readResetMountFile(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	_, root, registry := proofFixture()
	for i := range registry.Volumes {
		if registry.Volumes[i].UUID == root.Volume.UUID {
			registry.Volumes[i].MountPoint, registry.Volumes[i].AutoMount = "/ext_overlay", true
		}
	}
	if err := resetMountRegistry([]byte(mountFixture), root, registry); err != nil {
		t.Fatal("sandbox mount was treated as an independent fstab owner", err)
	}
}
