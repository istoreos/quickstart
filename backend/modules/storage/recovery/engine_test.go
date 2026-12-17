package recovery

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

func engineFixture(t *testing.T, body string) Engine {
	t.Helper()
	file := filepath.Join(t.TempDir(), "engine")
	if e := os.WriteFile(file, []byte("#!/bin/sh\n"+body), 0700); e != nil {
		t.Fatal(e)
	}
	return Engine{Path: file}
}
func TestEnginePinsDirectoriesAndStripsAmbientSecrets(t *testing.T) {
	t.Setenv("BACKUPREPO_REPOSITORY_PASSWORD", "must-not-reach-child")
	e := engineFixture(t, `test -z "$BACKUPREPO_REPOSITORY_PASSWORD" || exit 5
for arg do
 case "$arg" in local://*) target=${arg#local://};test -d "$target" || exit 6;; esac
done
printf '%s\n' '{"schemaVersion":1,"status":"succeeded","result":{"repoID":"fixture-repo"}}'
`)
	repo, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	state, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	id, err := e.Init(context.Background(), repo, state, "fixture-repo")
	if err != nil || id != "fixture-repo" {
		t.Fatal(id, err)
	}
}
func TestEngineDoesNotExposeUntrustedErrorText(t *testing.T) {
	e := engineFixture(t, `printf '%s\n' '{"schemaVersion":1,"status":"failed","error":{"code":"integrity","message":"private-path credential-value"}}';exit 1`)
	_, err := e.invoke(context.Background(), nil, nil, nil, nil, func([]string) []string { return []string{"capabilities"} })
	if err == nil || !strings.Contains(err.Error(), "integrity") || strings.Contains(err.Error(), "private-path") || strings.Contains(err.Error(), "credential") {
		t.Fatal(err)
	}
}
func TestEngineTimeoutKillsReaderAndReturnsContextResult(t *testing.T) {
	file := filepath.Join(t.TempDir(), "engine")
	if e := os.WriteFile(file, []byte("#!/usr/bin/python3\nimport time\ntime.sleep(30)\n"), 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := (Engine{Path: file}).Capabilities(ctx); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
}

func TestEngineTimeoutReleasesDescendantLeaseAndPipes(t *testing.T) {
	root := t.TempDir()
	pidfile := filepath.Join(root, "child.pid")
	engine := filepath.Join(root, "engine")
	// Exercise the real command boundary: a child inherits the host lease and
	// output pipes, so killing only the engine parent cannot finish cleanup.
	program := fmt.Sprintf("#!/usr/bin/python3\nimport subprocess,time\np=subprocess.Popen(['/bin/sleep','30'],pass_fds=(3,))\nopen(%q,'w').write(str(p.pid))\ntime.sleep(30)\n", pidfile)
	if err := os.WriteFile(engine, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(root, "lease"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(lease.WithLock(context.Background(), lock), 200*time.Millisecond)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- (Engine{Path: engine}).Capabilities(ctx) }()
	var result error
	timedOut := false
	select {
	case result = <-finished:
	case <-time.After(2 * time.Second):
		timedOut = true
	}
	lock.Close()
	probe, err := os.OpenFile(filepath.Join(root, "lease"), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	leaseError := unix.Flock(int(probe.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	// Always clean the test's exact child, including against the pre-fix code.
	if raw, err := os.ReadFile(pidfile); err == nil {
		pid, err := strconv.Atoi(string(raw))
		if err != nil || pid <= 1 {
			t.Fatal("bad child identity", err)
		}
		if child, err := os.FindProcess(pid); err == nil {
			_ = child.Kill()
		}
	} else {
		t.Fatal("engine never spawned the lease-holding child", err)
	}
	if timedOut {
		select {
		case result = <-finished:
		case <-time.After(time.Second):
			t.Fatal("engine did not reap after test cleanup")
		}
		t.Error("engine cancellation waited on a surviving descendant's output pipe")
	}
	if result != context.DeadlineExceeded {
		t.Error(result)
	}
	if leaseError != nil {
		t.Error("cancelled engine descendant retained the host lease", leaseError)
	}
}
func TestSelectedRootsStayInsideViewAndDoNotDuplicateCoverage(t *testing.T) {
	for _, roots := range [][]string{nil, {"."}, {"../etc"}, {"/etc"}, {"a/../b"}, {"a", "a/b"}, {"a", "a"}, {"a\x00b"}} {
		if _, e := canonicalRoots(roots); e == nil {
			t.Fatal(roots)
		}
	}
	got, e := canonicalRoots([]string{"data", "sbin/init"})
	if e != nil || strings.Join(got, ",") != "data,sbin/init" {
		t.Fatal(got, e)
	}
}
func TestRestoreUsesPinnedWorkingDirectoryAfterPathReplacement(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "destination")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	destination, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer destination.Close()
	retained := filepath.Join(base, "retained")
	if err = os.Rename(path, retained); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	e := engineFixture(t, `printf retained > file
printf '%s\n' '{"schemaVersion":1,"status":"succeeded","result":{}}'`)
	repo, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	state, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	if err = e.Restore(context.Background(), repo, state, destination, "revision"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(retained, "file")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(path, "file")); !os.IsNotExist(err) {
		t.Fatal("wrote into replacement directory", err)
	}
}
