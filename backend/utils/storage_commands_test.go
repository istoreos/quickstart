package utils

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageCommandsStopAtFirstFailure(t *testing.T) {
	for _, capture := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "must-not-exist")
		commands := []string{"exit 17", "touch " + ShellQuote(path)}
		var err error
		if capture {
			_, _, err = StorageOutErr(context.Background(), commands, 0)
		} else {
			err = StorageRun(context.Background(), commands, 0)
		}
		if err == nil {
			t.Fatal("first failure lost")
		}
		if _, err = os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("later command executed")
		}
	}
}
