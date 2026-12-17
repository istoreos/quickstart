package lvmguard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

type reporter string

func (r reporter) Output(context.Context, string, ...string) ([]byte, error) { return []byte(r), nil }
func TestConfigurationRequiresKnownLocalVGFileLocking(t *testing.T) {
	for _, raw := range []string{`locking_dir="/var/lock/lvm"
use_lvmlockd=0
locking_type=1`, `locking_dir="/var/lock/lvm"
use_lvmlockd=1
locking_type=1`, `locking_dir="/var/lock/lvm"
use_lvmlockd=0
locking_type=0`, `locking_dir="relative"
use_lvmlockd=0
locking_type=1`, `locking_dir="/var/lock/lvm"
use_lvmlockd=0
locking_type=1
locking_type=1`} {
		dir, err := Directory(context.Background(), reporter(raw))
		if raw == `locking_dir="/var/lock/lvm"
use_lvmlockd=0
locking_type=1` {
			if err != nil || dir != "/var/lock/lvm" {
				t.Fatal(dir, err)
			}
		} else if err == nil {
			t.Fatal("unsupported/ambiguous locking accepted", raw)
		}
	}
}
func TestVGFileLockExcludesExternalWritersAndRejectsSymlinks(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-owned native VG lock protocol also executed in isolated VM")
	}
	dir, err := os.MkdirTemp("/tmp", "quickstart-lvmguard-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	lock, err := Acquire(dir, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.OpenFile(filepath.Join(dir, "V_fixture"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err = unix.Flock(int(other.Fd()), unix.LOCK_EX|unix.LOCK_NB); !errors.Is(err, unix.EWOULDBLOCK) {
		t.Fatal("concurrent LVM writer was not excluded", err)
	}
	lock.Close()
	if err = unix.Flock(int(other.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal("VG lock leaked after completion", err)
	}
	unix.Flock(int(other.Fd()), unix.LOCK_UN)
	if err = os.Symlink("V_fixture", filepath.Join(dir, "V_symlink")); err != nil {
		t.Fatal(err)
	}
	if f, err := Acquire(dir, "symlink"); err == nil {
		f.Close()
		t.Fatal("symlink lock accepted")
	}
}
