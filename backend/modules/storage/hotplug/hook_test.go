package hotplug

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func firmwareDemo(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "integration", "istoreos-24.10", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestSystemHooksRouteWithoutQuickstart(t *testing.T) {
	for _, tc := range []struct{ hook, action, device, skip, port, want string }{
		{"10-mount", "add", "sdd1", "", "0", "block:add:sdd1:hotplug\n"},
		{"10-mount", "remove", "sdd1", "", "0", "block:remove:sdd1:hotplug\n"},
		{"10-mount", "add", "sdd1", "sdd1\n", "0", ""},
		{"10-mount", "add", "sdd10", "sdd1\n", "0", "block:add:sdd10:hotplug\n"},
		{"10-mount", "add", "dm-0", "", "0", "policy:add:dm-0:block\n"},
		{"10-mount", "remove", "loop3", "", "0", "policy:remove:loop3:block\n"},
		{"09-blockmount", "add", "sdd1", "", "0", ""},
		{"09-blockmount", "add", "sdd1", "", "1", "port:add:sdd1\n"},
		{"09-blockmount", "add", "sdd1", "sdd1\n", "1", ""},
		{"09-blockmount", "add", "dm-0", "", "1", "policy:add:dm-0:port\n"},
		{"09-blockmount", "add", "loop3", "", "1", "policy:add:loop3:port\n"},
		{"09-blockmount", "remove", "dm-0", "", "1", ""},
	} {
		t.Run(tc.hook+"-"+tc.action+"-"+tc.device+"-"+tc.port+"-"+tc.skip, func(t *testing.T) {
			root := t.TempDir()
			trace, list := filepath.Join(root, "trace"), filepath.Join(root, "skip.list")
			write := func(name, content string, mode os.FileMode) string {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.WriteFile(path, []byte(content), mode); err != nil {
					t.Fatal(err)
				}
				return path
			}
			if tc.skip != "" {
				write("skip.list", tc.skip, 0600)
			}
			block := write("block", "#!/bin/sh\nprintf 'block:%s:%s:%s\\n' \"$ACTION\" \"$DEVNAME\" \"$1\" >> \"$TRACE\"\n", 0700)
			policy := write("policy", "#!/bin/sh\nprintf 'policy:%s:%s:%s\\n' \"$ACTION\" \"$DEVNAME\" \"$1\" >> \"$TRACE\"\n", 0700)
			port := write("port", "#!/bin/sh\nprintf 'port:%s:%s\\n' \"$ACTION\" \"$DEVNAME\" >> \"$TRACE\"\n", 0700)
			write("uci", "#!/bin/sh\necho \"$PORT_MOUNT\"\n", 0700)
			source := strings.NewReplacer("/run/quickstart/storage-hotplug-skip.list", list,
				"/usr/libexec/block-hotplug-policy", policy, "/usr/libexec/blockmount.sh", port,
				"/sbin/block", block).Replace(firmwareDemo(t, tc.hook))
			if strings.Contains(source, "/usr/sbin/quickstart") || strings.Contains(source, "/usr/libexec/quickstart-storage-guard") {
				t.Fatal("system hook calls Quickstart")
			}
			hook := write("hook", source, 0600)
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			cmd.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "ACTION="+tc.action,
				"DEVNAME="+tc.device, "PORT_MOUNT="+tc.port, "TRACE="+trace)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("hook: %v: %s", err, output)
			}
			actual, err := os.ReadFile(trace)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(actual) != tc.want {
				t.Fatalf("trace=%q want=%q", actual, tc.want)
			}
		})
	}
}

func TestSystemMountFenceOnlyAcknowledgesNewMatchingChange(t *testing.T) {
	root := t.TempDir()
	request, ack := filepath.Join(root, "request"), filepath.Join(root, "ack")
	hook := filepath.Join(root, "hook")
	source := strings.NewReplacer("/run/quickstart/storage-hotplug-fence.request", request,
		"/run/quickstart/storage-hotplug-fence.ack", ack).Replace(firmwareDemo(t, "10-mount"))
	if err := os.WriteFile(hook, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request, []byte("sdd 100 abcdef\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, device, sequence, want string }{
		{"old", "sdd", "100", ""}, {"wrong-device", "sde", "101", ""}, {"matching", "sdd", "101", "abcdef\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(ack)
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			cmd.Env = append(os.Environ(), "ACTION=change", "DEVNAME="+tc.device, "SEQNUM="+tc.sequence)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fence: %v: %s", err, output)
			}
			actual, err := os.ReadFile(ack)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(actual) != tc.want {
				t.Fatalf("ack=%q want=%q", actual, tc.want)
			}
		})
	}
}
