package sandboxboot

import (
	"os"
	"testing"
)

func TestPrivateUpperCannotBeAcknowledgedAsBootableSystemRoot(t *testing.T) {
	path := t.TempDir()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, mode := range []os.FileMode{0700, 0711, 0750, 0775, 0777, 0755} {
		if err = file.Chmod(mode); err != nil {
			t.Fatal(err)
		}
		if err = CheckRootMode(file); (err == nil) != (mode == 0755) {
			t.Fatalf("%o: %v", mode, err)
		}
	}
}
