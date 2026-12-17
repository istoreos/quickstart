package hotplug

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCheckRejectsWritableParentsAndSymlinksWithoutRepairingThem(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "quickstart-hotplug-install-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	guard, hook := filepath.Join(root, "usr/libexec/guard"), filepath.Join(root, "etc/hotplug.d/block/10-mount")
	for _, path := range []string{filepath.Dir(guard), filepath.Dir(hook)} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	native := Native{Guard: guard, HookPath: hook}
	if err := native.CheckInstallPaths(); err != nil {
		t.Fatal(err)
	}
	usr := filepath.Join(root, "usr")
	if err := os.Chmod(usr, 0775); err != nil {
		t.Fatal(err)
	}
	if err := native.CheckInstallPaths(); err == nil || !strings.Contains(err.Error(), "HOTPLUG_INSTALL_PATH_UNTRUSTED") {
		t.Fatal(err)
	}
	if info, err := os.Stat(usr); err != nil || info.Mode().Perm() != 0775 {
		t.Fatal("check changed directory permissions", info, err)
	}
	if _, err := os.Stat(guard); !os.IsNotExist(err) {
		t.Fatal("check created a component", err)
	}
	if err := os.Chmod(usr, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(usr, usr+"-real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(usr+"-real", usr); err != nil {
		t.Fatal(err)
	}
	if err := native.CheckInstallPaths(); err == nil {
		t.Fatal("symlink parent accepted")
	}
}

func TestProtocolOutputLimitCannotBeBypassedByIOCopy(t *testing.T) {
	output := &protocolOutput{}
	// os/exec copies from a pipe. LimitedReader has no WriterTo method, so
	// this also catches an accidentally promoted, unbounded ReadFrom method.
	_, err := io.Copy(output, io.LimitReader(strings.NewReader(strings.Repeat("x", 4096)), 4096))
	if err == nil || output.Len() > 256 {
		t.Fatal("protocol output limit bypassed", output.Len(), err)
	}
}
