package hotplug

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func firmwareDemo(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "integration", "istoreos-24.10", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Run the real hook with task-owned commands; never invoke host block tools.
func TestBlockMountHookUsesExactTemporaryNames(t *testing.T) {
	for _, tc := range []struct {
		name, action, device, list, want string
		symlink                          bool
	}{
		{"ordinary-add", "add", "sdd1", "", "native:add:hotplug\n", false},
		{"ordinary-remove", "remove", "sdd1", "", "native:remove:hotplug\n", false},
		{"listed-add", "add", "sdd1", "sdd\nsdd1\n", "", false},
		{"listed-remove", "remove", "sdd1", "sdd1\n", "", false},
		{"exact-name", "add", "sdd10", "sdd1\n", "native:add:hotplug\n", false},
		{"symlink-list", "add", "sdd1", "sdd1\n", "native:add:hotplug\n", true},
		{"mapper-keeps-guard", "add", "dm-0", "", "guard:add:storage-guard:block-hotplug\n", false},
		{"other-action", "change", "sdd1", "sdd1\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			guard, native, trace, list := filepath.Join(root, "guard"), filepath.Join(root, "native"), filepath.Join(root, "trace"), filepath.Join(root, "skip.list")
			write := func(path, source string, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, []byte(source), mode); err != nil {
					t.Fatal(err)
				}
			}
			write(native, "#!/bin/sh\nprintf 'native:%s:%s\\n' \"$ACTION\" \"$1\" >> \"$TRACE\"\n", 0700)
			write(guard, "#!/bin/sh\nprintf 'guard:%s:%s:%s\\n' \"$ACTION\" \"$1\" \"$2\" >> \"$TRACE\"\n", 0700)
			if tc.list != "" {
				if tc.symlink {
					actual := filepath.Join(root, "actual.list")
					write(actual, tc.list, 0600)
					if err := os.Symlink(actual, list); err != nil {
						t.Fatal(err)
					}
				} else {
					write(list, tc.list, 0600)
				}
			}
			hook := filepath.Join(root, "hook")
			write(hook, strings.NewReplacer("/run/quickstart/storage-hotplug-skip.list", list, "/usr/sbin/quickstart", guard, "/sbin/block", native).Replace(string(firmwareDemo(t, "10-mount"))), 0600)
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			cmd.Env = append(os.Environ(), "ACTION="+tc.action, "DEVNAME="+tc.device, "TRACE="+trace)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("hook failed: %v: %s", err, output)
			}
			actual, readErr := os.ReadFile(trace)
			if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatal(readErr)
			}
			if string(actual) != tc.want {
				t.Fatalf("trace=%q want=%q output=%s", actual, tc.want, output)
			}
		})
	}
}

func TestPortMountHookUsesSameNamesBeforeMounting(t *testing.T) {
	for _, tc := range []struct {
		name, device, list, want string
	}{
		{"listed", "sdd1", "sdd1\n", ""},
		{"other-device", "sdd10", "sdd1\n", "port:sdd10\n"},
		{"no-list", "sdd1", "", "port:sdd1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			list, port, trace := filepath.Join(root, "skip.list"), filepath.Join(root, "port"), filepath.Join(root, "trace")
			if err := os.WriteFile(filepath.Join(root, "uci"), []byte("#!/bin/sh\necho 1\n"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(port, []byte("#!/bin/sh\nprintf 'port:%s\\n' \"$DEVNAME\" >> \"$TRACE\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			if tc.list != "" {
				if err := os.WriteFile(list, []byte(tc.list), 0600); err != nil {
					t.Fatal(err)
				}
			}
			hook := filepath.Join(root, "hook")
			source := strings.NewReplacer("/run/quickstart/storage-hotplug-skip.list", list, "/usr/libexec/blockmount.sh", port).Replace(string(firmwareDemo(t, "09-blockmount")))
			if err := os.WriteFile(hook, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			cmd.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "ACTION=add", "DEVNAME="+tc.device, "TRACE="+trace)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("port hook failed: %v: %s", err, output)
			}
			actual, readErr := os.ReadFile(trace)
			if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatal(readErr)
			}
			if string(actual) != tc.want {
				t.Fatalf("trace=%q want=%q output=%s", actual, tc.want, output)
			}
		})
	}
}

func TestSystemMountDemoAcknowledgesOnlyNewMatchingChange(t *testing.T) {
	root := t.TempDir()
	request, ack, hook := filepath.Join(root, "request"), filepath.Join(root, "ack"), filepath.Join(root, "hook")
	source := strings.NewReplacer("/run/quickstart/storage-hotplug-fence.request", request, "/run/quickstart/storage-hotplug-fence.ack", ack).Replace(string(firmwareDemo(t, "10-mount")))
	if err := os.WriteFile(hook, []byte(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request, []byte("sdd 100 abcdef\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, action, device, sequence, want string }{
		{"old", "change", "sdd", "100", ""},
		{"wrong-device", "change", "sde", "101", ""},
		{"matching", "change", "sdd", "101", "abcdef\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(ack)
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			cmd.Env = append(os.Environ(), "ACTION="+tc.action, "DEVNAME="+tc.device, "SEQNUM="+tc.sequence)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fence hook failed: %v: %s", err, output)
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

func TestSystemMountDemoUsesStableVGOwnershipOnlyForDMAdd(t *testing.T) {
	const owned = "vm20PlUd5rfpeRypaZct4n64Nw8ov0PT"
	for _, tc := range []struct {
		name, action, uuid, list, want string
	}{
		{"owned-system", "add", "LVM-" + owned + strings.Repeat("a", 32), "system", ""},
		{"owned-hostapp", "add", "LVM-" + owned + strings.Repeat("a", 32), "hostapp", ""},
		{"foreign", "add", "LVM-" + strings.Repeat("b", 64), "system", "guard:add:storage-guard:block-hotplug\n"},
		{"malformed-short-id", "add", "LVM-" + owned, "system", "guard:add:storage-guard:block-hotplug\n"},
		{"remove-stays-guarded", "remove", "LVM-" + owned + strings.Repeat("a", 32), "system", "guard:remove:storage-guard:block-hotplug\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			trace, guard, hook := filepath.Join(root, "trace"), filepath.Join(root, "guard"), filepath.Join(root, "hook")
			sys := filepath.Join(root, "sys/class/block/dm-0/dm")
			lists := filepath.Join(root, "lists")
			if err := os.MkdirAll(sys, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(lists, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sys, "uuid"), []byte(tc.uuid+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(lists, "hotplug-owned-vgs."+tc.list+".list"), []byte(owned+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(guard, []byte("#!/bin/sh\nprintf 'guard:%s:%s:%s\\n' \"$ACTION\" \"$1\" \"$2\" >> \"$TRACE\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			source := strings.NewReplacer("/usr/sbin/quickstart", guard, "/sys/class/block/", filepath.Join(root, "sys/class/block")+"/", "/etc/quickstart/storage/", lists+"/").Replace(string(firmwareDemo(t, "10-mount")))
			if err := os.WriteFile(hook, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			cmd.Env = append(os.Environ(), "ACTION="+tc.action, "DEVNAME=dm-0", "TRACE="+trace)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("hook failed: %v: %s", err, output)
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
