package hotplug

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the actual embedded hook with task-owned commands, never host block tools.
func TestOwnedBlockMountHookKeepsNativeFallbackWithoutBypassingGuardFailure(t *testing.T) {
	for _, tc := range []struct {
		name, action, guard, want string
		code                      int
	}{
		{"guard-add", "add", "installed", "guard:add:storage-guard:block-hotplug\n", 0},
		{"guard-remove", "remove", "installed", "guard:remove:storage-guard:block-hotplug\n", 0},
		{"guard-failure", "add", "failed", "guard:add:storage-guard:block-hotplug\n", 7},
		{"no-guard-add", "add", "missing", "native:add:hotplug\n", 0},
		{"no-guard-remove", "remove", "missing", "native:remove:hotplug\n", 0},
		{"dangling-guard", "add", "dangling", "", 127},
		{"other-event", "change", "installed", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			guard, native, trace := filepath.Join(root, "guard"), filepath.Join(root, "native"), filepath.Join(root, "trace")
			write := func(path, source string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(source), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write(native, "#!/bin/sh\nprintf 'native:%s:%s\\n' \"$ACTION\" \"$1\" >> \"$TRACE\"\n")
			if tc.guard == "installed" || tc.guard == "failed" {
				write(guard, "#!/bin/sh\nprintf 'guard:%s:%s:%s\\n' \"$ACTION\" \"$1\" \"$2\" >> \"$TRACE\"\nexit \"$GUARD_EXIT\"\n")
			} else if tc.guard == "dangling" {
				if err := os.Symlink(filepath.Join(root, "absent"), guard); err != nil {
					t.Fatal(err)
				}
			}
			hook := filepath.Join(root, "hook")
			write(hook, strings.NewReplacer("/usr/sbin/quickstart", guard, "/sbin/block", native).Replace(string(hookContents)))
			cmd := exec.Command("/bin/sh", "-c", `. "$1"`, "hook-test", hook)
			guardExit := "0"
			if tc.guard == "failed" {
				guardExit = "7"
			}
			cmd.Env = append(os.Environ(), "ACTION="+tc.action, "TRACE="+trace, "GUARD_EXIT="+guardExit)
			output, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				if exit, ok := err.(*exec.ExitError); ok {
					code = exit.ExitCode()
				} else {
					t.Fatal(err)
				}
			}
			actual, readErr := os.ReadFile(trace)
			if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatal(readErr)
			}
			if code != tc.code || string(actual) != tc.want {
				t.Fatalf("code=%d want=%d trace=%q want=%q output=%s", code, tc.code, actual, tc.want, output)
			}
		})
	}
}
