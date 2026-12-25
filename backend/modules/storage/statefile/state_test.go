package statefile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func temp(t *testing.T) string {
	t.Helper()
	dir, e := os.MkdirTemp("/tmp", "quickstart-private-state-test-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
func TestPrivateStateCASAndBoundedFailurePreserveExistingRecord(t *testing.T) {
	path := filepath.Join(temp(t), "state.json")
	s := Store{Path: path, Limit: 128}
	var state struct {
		Version int `json:"version"`
	}
	state.Version = 1
	raw, e := s.Save(state, nil)
	if e != nil {
		t.Fatal(e)
	}
	state.Version = 2
	if _, e = s.Save(state, nil); e == nil {
		t.Fatal("stale writer overwrote state")
	}
	if _, e = s.Save(string(bytes.Repeat([]byte("a"), 256)), raw); e == nil {
		t.Fatal("oversized record accepted")
	}
	current, e := s.Load(&state)
	if e != nil || state.Version != 1 || !bytes.Equal(current, raw) {
		t.Fatal(state, e)
	}
	state.Version = 2
	if _, e = s.Save(state, raw); e != nil {
		t.Fatal(e)
	}
}
func TestUntrustedOrMalformedRecordIsNeverOverwritten(t *testing.T) {
	for _, kind := range []string{"symlink", "public", "malformed", "unknown-fields", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			dir := temp(t)
			path := filepath.Join(dir, "state.json")
			s := Store{Path: path, Limit: 64}
			switch kind {
			case "symlink":
				target := filepath.Join(dir, "original")
				_ = os.WriteFile(target, []byte(`{"version":1}`), 0600)
				_ = os.Symlink(target, path)
			case "public":
				_ = os.WriteFile(path, []byte(`{"version":1}`), 0644)
			case "malformed":
				_ = os.WriteFile(path, []byte(`{"version":`), 0600)
			case "unknown-fields":
				_ = os.WriteFile(path, []byte(`{"version":1,"unexpected":true}`), 0600)
			case "oversized":
				_ = os.WriteFile(path, bytes.Repeat([]byte("a"), 65), 0600)
			}
			before, _ := os.ReadFile(path)
			var record struct {
				Version int `json:"version"`
			}
			if _, e := s.Load(&record); e == nil {
				t.Fatal("untrusted record accepted")
			}
			if kind != "unknown-fields" {
				if _, e := s.Save(record, nil); e == nil {
					t.Fatal("bad state overwritten")
				}
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("original record changed")
			}
		})
	}
}

func TestRemoveRequiresTrustedExactRecordAndPreservesOtherFiles(t *testing.T) {
	for _, mode := range []string{"valid", "stale", "empty", "symlink", "public"} {
		t.Run(mode, func(t *testing.T) {
			dir := temp(t)
			s := Store{Path: filepath.Join(dir, "root.json"), Limit: 128}
			raw, err := s.Save(map[string]int{"version": 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			other := filepath.Join(dir, "other.json")
			if err = os.WriteFile(other, []byte(`{"retained":true}`), 0600); err != nil {
				t.Fatal(err)
			}
			expected := raw
			switch mode {
			case "stale":
				expected = []byte(`{"version":2}`)
			case "empty":
				expected = nil
			case "symlink":
				if err = os.Remove(s.Path); err == nil {
					err = os.Symlink(other, s.Path)
				}
			case "public":
				err = os.Chmod(s.Path, 0644)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Remove(expected); (err == nil) != (mode == "valid") {
				t.Fatal(mode, err)
			}
			if _, err = os.Lstat(s.Path); os.IsNotExist(err) != (mode == "valid") {
				t.Fatal("wrong removal result", mode, err)
			}
			if value, err := os.ReadFile(other); err != nil || string(value) != `{"retained":true}` {
				t.Fatal("unrelated file changed", err)
			}
		})
	}
}
