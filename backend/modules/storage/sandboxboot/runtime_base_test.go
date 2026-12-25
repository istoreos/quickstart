package sandboxboot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestBaseRuntimeUsesOnlyMatchingTrustedBaseViewAndRealStartup(t *testing.T) {
	for _, mode := range []string{"valid-upper", "valid-rom", "valid-rom-mode-bits", "valid-single", "opaque-complete", "opaque-startup-hidden", "wrong-backend", "parent-link", "leaf-link", "fifo", "writable-parent", "opaque", "redirect", "metacopy", "missing-service", "startup-foreign", "startup-disabled", "startup-upper-only"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			upperPath, romPath := filepath.Join(root, "upper"), filepath.Join(root, "rom")
			for _, dir := range []string{upperPath, romPath} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			expected := RuntimeIdentity{Protocol: RuntimeProtocol}
			items := []struct {
				path string
				hash *string
				mode os.FileMode
			}{{"usr/sbin/quickstart", &expected.BackendSHA256, 0700}, {"usr/libexec/quickstart-storage-guard", &expected.GuardSHA256, 0700}, {"etc/init.d/quickstart", &expected.ServiceSHA256, 0700}, {"www/luci-static/quickstart/index.js", &expected.WebSHA256, 0600}}
			for _, item := range items {
				raw := []byte("trusted-runtime:" + item.path)
				sum := sha256.Sum256(raw)
				*item.hash = hex.EncodeToString(sum[:])
				path := filepath.Join(romPath, item.path)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, item.mode); err != nil {
					t.Fatal(err)
				}
				if mode != "valid-rom" && mode != "valid-rom-mode-bits" {
					path = filepath.Join(upperPath, item.path)
					if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, raw, item.mode); err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "valid-single" {
				expected.Protocol = RuntimeProtocolV2
				expected.GuardSHA256 = ""
				for _, layer := range []string{upperPath, romPath} {
					if err := os.Remove(filepath.Join(layer, "usr/libexec/quickstart-storage-guard")); err != nil {
						t.Fatal(err)
					}
				}
			}
			startup := filepath.Join(romPath, "etc/rc.d")
			if err := os.MkdirAll(startup, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../init.d/quickstart", filepath.Join(startup, "S99quickstart")); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "valid-rom-mode-bits":
				// Model the verified immutable ROM role with the actual image's
				// mode bits. The public wrapper separately proves read-only
				// squashfs; this private fixture does not grant that capability.
				os.Chmod(filepath.Join(romPath, "etc/init.d"), 0775)
				os.Chmod(filepath.Join(romPath, "www/luci-static"), 0775)
			case "wrong-backend":
				os.WriteFile(filepath.Join(upperPath, items[0].path), []byte("old backend"), 0700)
			case "parent-link":
				os.Rename(filepath.Join(upperPath, "usr/sbin"), filepath.Join(root, "escaped"))
				os.Symlink(filepath.Join(root, "escaped"), filepath.Join(upperPath, "usr/sbin"))
			case "leaf-link":
				path := filepath.Join(upperPath, items[3].path)
				os.Remove(path)
				os.Symlink(filepath.Join(romPath, items[3].path), path)
			case "fifo":
				path := filepath.Join(upperPath, items[3].path)
				os.Remove(path)
				if err := unix.Mkfifo(path, 0600); err != nil {
					t.Fatal(err)
				}
			case "writable-parent":
				os.Chmod(filepath.Join(upperPath, "usr/sbin"), 0770)
			case "opaque-complete":
				if err := unix.Setxattr(filepath.Join(upperPath, "www/luci-static/quickstart"), "user.overlay.opaque", []byte("y"), 0); err != nil {
					t.Fatal(err)
				}
			case "opaque-startup-hidden":
				os.MkdirAll(filepath.Join(upperPath, "etc/rc.d"), 0755)
				if err := unix.Setxattr(filepath.Join(upperPath, "etc/rc.d"), "user.overlay.opaque", []byte("y"), 0); err != nil {
					t.Fatal(err)
				}
			case "opaque", "redirect":
				name := "user.overlay." + mode
				if err := unix.Setxattr(filepath.Join(upperPath, "usr"), name, []byte("y"), 0); err != nil {
					t.Fatal(err)
				}
				if mode == "opaque" {
					// The matching ROM backend is hidden by this actual opaque
					// upper directory. It must never be used as a fallback.
					os.Remove(filepath.Join(upperPath, items[0].path))
				}
			case "metacopy":
				if err := unix.Setxattr(filepath.Join(upperPath, items[0].path), "user.overlay.metacopy", []byte("y"), 0); err != nil {
					t.Fatal(err)
				}
			case "missing-service":
				os.Remove(filepath.Join(upperPath, items[2].path))
				os.Remove(filepath.Join(romPath, items[2].path))
			case "startup-foreign":
				os.MkdirAll(filepath.Join(upperPath, "etc/rc.d"), 0755)
				os.Symlink("../init.d/other", filepath.Join(upperPath, "etc/rc.d/S99quickstart"))
			case "startup-disabled":
				os.Remove(filepath.Join(startup, "S99quickstart"))
			case "startup-upper-only":
				os.Remove(filepath.Join(startup, "S99quickstart"))
				os.MkdirAll(filepath.Join(upperPath, "etc/rc.d"), 0755)
				os.Symlink("../init.d/quickstart", filepath.Join(upperPath, "etc/rc.d/S95quickstart"))
			}
			upper, err := os.Open(upperPath)
			if err != nil {
				t.Fatal(err)
			}
			defer upper.Close()
			rom, err := os.Open(romPath)
			if err != nil {
				t.Fatal(err)
			}
			defer rom.Close()
			names, err := baseRuntimeStartupNames(upper, rom)
			if err == nil {
				err = compareBaseRuntime(context.Background(), expected, upper, rom, names)
			}
			allowed := mode == "valid-upper" || mode == "valid-rom" || mode == "valid-rom-mode-bits" || mode == "valid-single" || mode == "opaque-complete" || mode == "startup-upper-only"
			if (err == nil) != allowed {
				t.Fatal(mode, err)
			}
		})
	}
}

func TestBaseRuntimeNodeRejectsPathEscapeAndCancelledQualification(t *testing.T) {
	root := t.TempDir()
	fd, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer fd.Close()
	for _, path := range []string{"", ".", "..", "../outside", "/outside", "a/../outside", "a\n/b"} {
		if file, _, err := baseRuntimeNode(fd, fd, path); err == nil {
			file.Close()
			t.Fatal("path escape accepted", path)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	valid := RuntimeIdentity{Protocol: RuntimeProtocol, BackendSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", GuardSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ServiceSHA256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", WebSHA256: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
	if err = compareBaseRuntime(ctx, valid, fd, fd, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled runtime qualification continued", err)
	}
}

func TestBaseRuntimeLayerUsesActualMountAndCannotTreatMutableTreeAsROM(t *testing.T) {
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err = immutableRuntimeMount(int(dir.Fd())); err == nil {
		t.Fatal("a mutable directory acquired the ROM permission exemption")
	}
	mount, err := resetMountID(int(dir.Fd()), "")
	if err != nil {
		t.Fatal(err)
	}
	if err = runtimeNodeMount(int(dir.Fd()), mount); err != nil {
		t.Fatal(err)
	}
	other, err := os.Open("/proc")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err = runtimeNodeMount(int(other.Fd()), mount); err == nil {
		t.Fatal("a different mount inherited the qualified layer")
	}
}
