package ext4

import (
	"errors"
	"io"
	"testing"
)

type targetDirectoryProbe struct {
	names []string
	err   error
}

func (p targetDirectoryProbe) Readdirnames(int) ([]string, error) { return p.names, p.err }

func TestMountRequiresPositiveEmptyDirectoryEvidence(t *testing.T) {
	if err := checkEmptyMountTarget(targetDirectoryProbe{err: io.EOF}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []targetDirectoryProbe{{err: errors.New("read failed")}, {names: []string{"existing-file"}}, {names: []string{"partial-file"}, err: io.EOF}, {}} {
		if err := checkEmptyMountTarget(p); err == nil {
			t.Fatal("unknown or nonempty target accepted", p)
		}
	}
}
