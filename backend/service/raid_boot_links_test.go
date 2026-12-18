package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRaidEnableRequiresActualStartAndStopLinksToTheRightService(t *testing.T) {
	for _, kind := range []string{"complete", "missing-start", "wrong-target", "regular-file"} {
		t.Run(kind, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "rc.d")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(base, "init.d", "mdadm")
			if err := os.Symlink(script, filepath.Join(dir, "K98mdadm")); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "complete":
				if err := os.Symlink("../init.d/mdadm", filepath.Join(dir, "S10mdadm")); err != nil {
					t.Fatal(err)
				}
			case "wrong-target":
				if err := os.Symlink("../init.d/other", filepath.Join(dir, "S10mdadm")); err != nil {
					t.Fatal(err)
				}
			case "regular-file":
				if err := os.WriteFile(filepath.Join(dir, "S10mdadm"), []byte("not a symlink"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			err := verifyRaidBootLinks(dir, script)
			if (kind == "complete") != (err == nil) {
				t.Fatal(kind, err)
			}
		})
	}
}
