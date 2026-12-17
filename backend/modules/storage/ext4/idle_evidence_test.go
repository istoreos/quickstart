package ext4

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestIdleWindowStillRejectsExternalProbeNamedLsblk(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "100")
	if err := os.MkdirAll(filepath.Join(base, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"stat": "100 (lsblk) S 90 " + strings.Repeat("0 ", 17) + "12345", "mountinfo": "", "maps": ""} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "selected-file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(base, "fd", "3")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	key := deviceKey(info.Sys().(*syscall.Stat_t).Dev)
	release, err := blockprobe.Idle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	err = checkProcIdle(context.Background(), root, []inventory.Resource{{Kind: "partition", Details: map[string]string{"majorMinor": key}}}, false)
	if err == nil || !strings.Contains(err.Error(), "PROCESS_BUSY") || !strings.Contains(err.Error(), `comm="lsblk"`) {
		t.Fatal(err)
	}
}

func TestBusyEvidenceCapturesIdentityWithoutCommandsOrReusedParent(t *testing.T) {
	root := t.TempDir()
	write := func(pid, name, parent, start string) {
		t.Helper()
		base := filepath.Join(root, pid)
		if err := os.MkdirAll(base, 0700); err != nil {
			t.Fatal(err)
		}
		fields := append([]string{"S", parent}, strings.Fields(strings.Repeat("0 ", 17))...)
		fields = append(fields, start)
		if err := os.WriteFile(filepath.Join(base, "stat"), []byte(pid+" ("+name+") "+strings.Join(fields, " ")), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "cmdline"), []byte("credential-must-not-be-read"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("100", "probe ) name\n", "90", "12345")
	write("90", "quickstart", "1", "10000")
	id := readProcessIdentity(filepath.Join(root, "100"), "100")
	if id.name != "probe ) name\n" || id.start != "12345" || id.parent != "90" {
		t.Fatal(id)
	}
	err := processBusy(root, id, "raw-block/fd/3", "7:41").Error()
	for _, part := range []string{"PROCESS_BUSY", `comm="probe ) name\n"`, "start=12345", `parent="quickstart"`, "parentStart=10000", "use=raw-block/fd/3", "device=7:41"} {
		if !strings.Contains(err, part) {
			t.Fatal(err, part)
		}
	}
	if strings.Contains(err, "credential") || strings.Contains(err, "\n") {
		t.Fatal(err)
	}
	write("100", "reused", "90", "99999")
	err = processBusy(root, id, "mapping", "7:41").Error()
	if !strings.Contains(err, `comm="probe ) name\n"`) || strings.Contains(err, "quickstart") {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "100", "stat")); err != nil {
		t.Fatal(err)
	}
	if got := processBusy(root, id, "mapping", "7:41").Error(); !strings.Contains(got, "PROCESS_BUSY") || !strings.Contains(got, "start=12345") {
		t.Fatal(got)
	}
	if got := processBusy(root, readProcessIdentity(filepath.Join(root, "100"), "100"), "mapping", "7:41").Error(); !strings.Contains(got, "PROCESS_BUSY") {
		t.Fatal(got)
	}
}
