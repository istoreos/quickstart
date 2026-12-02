package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestPolicyExecutionLeasePrivateStableAndExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.lock")
	lease, err := AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Release() })
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private lease: %v %v", info, err)
	}
	if other, err := AcquirePolicyExecutionLease(path); !errors.Is(err, ErrPolicyExecutorBusy) {
		if other != nil {
			_ = other.Release()
		}
		t.Fatalf("two admitted executors: %v", err)
	}
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}
	other, err := AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, after) {
		t.Fatal("release deleted/replaced shared lock inode")
	}
}

func TestPolicyExecutionLeaseReleaseWithInheritedDescription(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.lock")
	owner, err := AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Release()
	inherited, err := unix.Dup(int(owner.file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(inherited)
	if err := owner.Release(); err != nil {
		t.Fatal(err)
	}
	replacement, err := AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatalf("inherited description delayed retirement: %v", err)
	}
	defer replacement.Release()
	if err := owner.Release(); err != nil {
		t.Fatal(err)
	}
	third, err := AcquirePolicyExecutionLease(path)
	if third != nil {
		_ = third.Release()
	}
	if !errors.Is(err, ErrPolicyExecutorBusy) {
		t.Fatalf("old owner disturbed replacement: %v", err)
	}
}

func TestPolicyExecutionLeaseRejectsUnsafeFiles(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "directory", "public", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.lock")
			switch kind {
			case "symlink":
				if err := os.WriteFile(path+".target", []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path+".target", path); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := unix.Mkfifo(path, 0600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "public":
				if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, 0666); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(path, path+".link"); err != nil {
					t.Fatal(err)
				}
			}
			if lease, err := AcquirePolicyExecutionLease(path); err == nil {
				_ = lease.Release()
				t.Fatal("unsafe lease admitted")
			}
			if kind == "symlink" || kind == "public" || kind == "hardlink" {
				raw, err := os.ReadFile(path)
				if err != nil || string(raw) != "preserve" {
					t.Fatal("modified rejected lease")
				}
			}
		})
	}
}

func TestPolicyExecutionLeaseFixture(t *testing.T) {
	if os.Getenv("QUICKSTART_POLICY_LEASE_FIXTURE") != "1" {
		return
	}
	lease, err := AcquirePolicyExecutionLease(os.Getenv("QUICKSTART_POLICY_LEASE_PATH"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("policy-lease-ready")
	_, _ = bufio.NewReader(os.Stdin).ReadByte()
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestPolicyExecutionLeaseRealProcessesAndCrash(t *testing.T) {
	for _, kill := range []bool{false, true} {
		t.Run(fmt.Sprintf("kill-%v", kill), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.lock")
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, binary, "-test.run=^TestPolicyExecutionLeaseFixture$")
			command.Env = append(os.Environ(), "QUICKSTART_POLICY_LEASE_FIXTURE=1", "QUICKSTART_POLICY_LEASE_PATH="+path)
			stdout, err := command.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdin, err := command.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if command.ProcessState == nil {
					_ = command.Process.Kill()
					_ = command.Wait()
				}
			}()
			line, err := bufio.NewReaderSize(stdout, 256).ReadSlice('\n')
			if err != nil || string(line) != "policy-lease-ready\n" {
				t.Fatalf("child lease handshake: %q %v", line, err)
			}
			if lease, err := AcquirePolicyExecutionLease(path); !errors.Is(err, ErrPolicyExecutorBusy) {
				if lease != nil {
					_ = lease.Release()
				}
				t.Fatalf("cross-process overlap: %v", err)
			}
			if kill {
				if err := command.Process.Kill(); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := stdin.Write([]byte("release\n")); err != nil {
					t.Fatal(err)
				}
			}
			err = command.Wait()
			if kill && err == nil || !kill && err != nil {
				t.Fatalf("child completion: %v", err)
			}
			lease, err := AcquirePolicyExecutionLease(path)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
		})
	}
}

func TestPolicyExecutionLeaseNotInheritedByHelpers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.lock")
	lease, err := AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "/bin/cat")
	command.Stdout = io.Discard
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = command.Wait() }()
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}
	other, err := AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatalf("helper inherited the executor lease: %v", err)
	}
	defer other.Release()
}

func TestAccessReconciliationStartupErrorIsVisibleAndJoinable(t *testing.T) {
	backend := &ServiceBackend{}
	failure := errors.New("injected restore failure")
	if err := backend.startLANPolicyReconciliation(context.Background(), func(context.Context) error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("unsafe startup success: %v", err)
	}
	if err := backend.startLANPolicyReconciliation(context.Background(), func(context.Context) error { t.Fatal("startup repeated"); return nil }); !errors.Is(err, failure) {
		t.Fatalf("forgot failed startup: %v", err)
	}
	backend.ClosePolicyProducers()
	if err := backend.WaitPolicyProducersAndFlush(context.Background()); err != nil {
		t.Fatal(err)
	}
}
