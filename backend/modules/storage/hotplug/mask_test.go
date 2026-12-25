package hotplug

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaskMountAtSelectsTopMountAndVerifiesReadOnly(t *testing.T) {
	const info = "1 0 0:1 / / rw - overlay overlay rw\n" +
		"42 1 0:2 / /etc/hotplug.d/block rw - tmpfs tmpfs rw\n" +
		"43 42 0:3 / /etc/hotplug.d/block ro,nosuid,nodev,noexec - tmpfs tmpfs ro\n"
	mount, err := maskMountAt(info, "/etc/hotplug.d/block")
	if err != nil || mount == nil || mount.ID != 43 || mount.Type != "tmpfs" || mount.Source != "tmpfs" || !mount.ReadOnly {
		t.Fatal("top read-only mask not identified", mount, err)
	}
	if other, err := maskMountAt(info, "/etc/hotplug.d/usb"); err != nil || other != nil {
		t.Fatal("unrelated mount misidentified", other, err)
	}
}

func TestMaskFenceAcknowledgesOnlyMatchingNewChange(t *testing.T) {
	dir := t.TempDir()
	request, ack := filepath.Join(dir, "request"), filepath.Join(dir, "ack")
	script := filepath.Join(dir, "fence")
	if err := os.WriteFile(script, []byte(maskFenceScript(request, ack)), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request, []byte("sdd 100 0123456789abcdef0123456789abcdef\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action, device, seq string
		want                bool
	}{
		{"add", "sdd", "101", false},
		{"change", "sde", "101", false},
		{"change", "sdd", "100", false},
		{"change", "sdd", "101", true},
	} {
		os.Remove(ack)
		cmd := exec.Command("sh", "-c", ". "+script)
		cmd.Env = append(os.Environ(), "ACTION="+tc.action, "DEVNAME="+tc.device, "SEQNUM="+tc.seq)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%+v: %v: %s", tc, err, output)
		}
		raw, err := os.ReadFile(ack)
		if tc.want && (err != nil || strings.TrimSpace(string(raw)) != "0123456789abcdef0123456789abcdef") {
			t.Fatalf("matching change not acknowledged: %+v %v %s", tc, err, raw)
		}
		if !tc.want && !os.IsNotExist(err) {
			t.Fatalf("unrelated event acknowledged: %+v %v %s", tc, err, raw)
		}
	}
}
