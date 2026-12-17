package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func TestInheritedHostLeaseKeepsParentLockedAndRejectsOtherInode(t *testing.T) {
	if dir := os.Getenv("QS_TEST_LEASE_CHILD_DIR"); dir != "" {
		m := New(nil, dir)
		err := m.WithInheritedHostLease(context.Background(), func(ctx context.Context) error {
			if !lease.Held(ctx) {
				return errors.New("inherited lease missing")
			}
			return nil
		})
		if os.Getenv("QS_TEST_LEASE_FOREIGN") == "1" {
			if err != nil {
				os.Exit(0)
			}
			os.Exit(21)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(22)
		}
		if err = m.WithHostLease(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrBusy) {
			os.Exit(23)
		}
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("/dev/shm", "qs-inherited-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	m := New(nil, dir)
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	err = m.WithHostLease(context.Background(), func(ctx context.Context) error {
		for _, foreign := range []bool{false, true} {
			cmd := exec.Command(path, "-test.run=^TestInheritedHostLeaseKeepsParentLockedAndRejectsOtherInode$")
			cmd.Env = append(os.Environ(), "QS_TEST_LEASE_CHILD_DIR="+dir)
			lease.Attach(ctx, cmd)
			if foreign {
				f, e := os.CreateTemp(t.TempDir(), "foreign-")
				if e != nil {
					return e
				}
				defer f.Close()
				cmd.ExtraFiles = []*os.File{f}
				cmd.Env = append(cmd.Env, "QS_TEST_LEASE_FOREIGN=1")
			}
			if out, e := cmd.CombinedOutput(); e != nil {
				t.Errorf("foreign=%v output=%s", foreign, out)
				return e
			}
			if e := New(nil, dir).WithHostLease(context.Background(), func(context.Context) error { return nil }); !errors.Is(e, ErrBusy) {
				return errors.New("child unlocked the surviving parent")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = New(nil, dir).WithHostLease(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal("lock leaked after parent completed", err)
	}
}
