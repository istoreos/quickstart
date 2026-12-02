package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRustPolicyRecoveryMarkerBlocksTakeoverRegardlessOfSchema(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".quickstart-policy.transaction")
	if err := checkPolicyTakeoverAt(root); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"unfinished", "{\"format\":999}", ""} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkPolicyTakeoverAt(root); !errors.Is(err, ErrRustPolicyRecoveryRequired) {
			t.Fatal("Go accepted an unresolved transaction", err)
		}
		after, _ := os.ReadFile(path)
		if string(after) != raw {
			t.Fatal("recovery marker modified")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "missing"), path); err != nil {
		t.Fatal(err)
	}
	if err := checkPolicyTakeoverAt(root); !errors.Is(err, ErrRustPolicyRecoveryRequired) {
		t.Fatal("dangling marker bypassed fence", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := checkPolicyTakeoverAt(root); !errors.Is(err, ErrRustPolicyRecoveryRequired) {
		t.Fatal("transaction directory bypassed fence", err)
	}
}
