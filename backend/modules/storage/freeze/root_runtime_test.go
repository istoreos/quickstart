package freeze

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRootRuntimeIsPrivateTmpfsWithoutInheritedConfiguration(t *testing.T) {
	parent, err := os.MkdirTemp("/dev/shm", "qs-root-runtime-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(parent)
	locks := filepath.Join(parent, "locks")
	if err = os.Mkdir(locks, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(locks)
	r, err := newRootLVMRuntime(parent, locks)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.close(); err != nil {
			t.Error(err)
		}
	})
	info, err := os.Stat(r.directory)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatal(info, err)
	}
	config, err := os.ReadFile(filepath.Join(r.directory, "lvm.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"backup=0", "archive=0", "use_devicesfile=0", "hints=\"none\"", "locking_dir=\"" + locks + "\"", "syslog=0", "/rom/usr/sbin/thin_check"} {
		if !strings.Contains(string(config), wanted) {
			t.Fatal("missing safe runtime setting", wanted)
		}
	}
	t.Setenv("LD_PRELOAD", "foreign-library")
	t.Setenv("LVM_COMMAND_PROFILE", "foreign-profile")
	cmd := r.command(context.Background(), "lvmconfig", "--validate")
	for _, entry := range cmd.Env {
		if strings.Contains(entry, "foreign-") {
			t.Fatal("inherited caller environment", entry)
		}
	}
	if cmd.Path != "/rom/lib/libc.so" || cmd.Args[3] != "/rom/sbin/lvm" || cmd.Dir != r.directory {
		t.Fatal(cmd.Path, cmd.Args, cmd.Dir)
	}
}

func TestRootRuntimeRejectsDiskAndSymlinkOrWritableLockNamespace(t *testing.T) {
	disk := t.TempDir()
	if r, err := newRootLVMRuntime(disk, disk); err == nil {
		_ = r.close()
		t.Fatal("disk-backed runtime admitted")
	}
	parent, err := os.MkdirTemp("/dev/shm", "qs-root-runtime-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(parent)
	locks := filepath.Join(parent, "locks")
	if err = os.Mkdir(locks, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(locks)
	link := filepath.Join(parent, "link")
	if err = os.Symlink(locks, link); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(link)
	if r, err := newRootLVMRuntime(parent, link); err == nil {
		_ = r.close()
		t.Fatal("symlink lock namespace admitted")
	}
	if err = os.Chmod(locks, 0777); err != nil {
		t.Fatal(err)
	}
	if r, err := newRootLVMRuntime(parent, locks); err == nil {
		_ = r.close()
		t.Fatal("foreign-writable lock namespace admitted")
	}
}
