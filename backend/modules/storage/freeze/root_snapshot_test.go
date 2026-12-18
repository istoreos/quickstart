package freeze

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSealedGuardExecutesWithoutRootBackedCodeAndCannotBeModified(t *testing.T) {
	if os.Getenv("QS_TEST_MEMFD_CHILD") == "1" {
		var fs unix.Statfs_t
		seals, err := unix.FcntlInt(5, unix.F_GET_SEALS, 0)
		if err != nil || unix.Statfs("/proc/self/exe", &fs) != nil || fs.Type != unix.TMPFS_MAGIC || seals&unix.F_SEAL_WRITE == 0 {
			os.Exit(19)
		}
		fmt.Print("sealed-child-ok")
		os.Exit(0)
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// SSD cache parents are group-writable by design and must not be trusted
	// execution paths. Copy this fixture into an owner-only tmpfs directory;
	// keep the real guard's parent checks strict.
	dir, err := os.MkdirTemp("/dev/shm", "qs-sealed-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	source, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	trusted := filepath.Join(dir, "guard")
	copy, err := os.OpenFile(trusted, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(copy, source)
	closeErr := copy.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	f, err := sealedGuard(trusted)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = unix.Pwrite(int(f.Fd()), []byte("bad"), 0); err != unix.EPERM {
		t.Fatal("sealed code remained writable", err)
	}
	if err = unix.Ftruncate(int(f.Fd()), 0); err != unix.EPERM {
		t.Fatal("sealed code remained truncatable", err)
	}
	dummy, err := os.CreateTemp(t.TempDir(), "descriptor-")
	if err != nil {
		t.Fatal(err)
	}
	defer dummy.Close()
	cmd := exec.Command("/proc/self/fd/5", "-test.run=^TestSealedGuardExecutesWithoutRootBackedCodeAndCannotBeModified$")
	cmd.ExtraFiles = []*os.File{dummy, dummy, f}
	cmd.Env = append(os.Environ(), "QS_TEST_MEMFD_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "sealed-child-ok" {
		t.Fatal(string(out), err)
	}
}

func TestSealedGuardRejectsSymlinkAndWritableExecutable(t *testing.T) {
	dir, err := os.MkdirTemp("/dev/shm", "qs-sealed-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "guard")
	if err := os.WriteFile(path, []byte("untrusted"), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0777); err != nil {
		t.Fatal(err)
	}
	if f, err := sealedGuard(path); err == nil {
		f.Close()
		t.Fatal("writable executable accepted")
	}
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if f, err := sealedGuard(link); err == nil {
		f.Close()
		t.Fatal("symlink executable accepted")
	}
}

func TestSnapshotArgumentsRemainFixedReadOnlyInactiveAndBound(t *testing.T) {
	r := SnapshotRequest{PointID: strings.Repeat("a", 32), PVPath: "/dev/quickstart-lvm-owned/pv"}
	r.Pool.VGName = "qs_one"
	r.Pool.Tag = "quickstart.one"
	r.Volume.Name = "vol_root"
	args := strings.Join(snapshotArgs(r), " ")
	for _, wanted := range []string{"--permission r", "--activate n", "--setactivationskip y", "--devices /dev/quickstart-lvm-owned/pv", "qs_one/vol_root", "quickstart.point." + r.PointID} {
		if !strings.Contains(args, wanted) {
			t.Fatal(args, wanted)
		}
	}
}
