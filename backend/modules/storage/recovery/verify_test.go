package recovery

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lukechampine.com/blake3"
)

func manifestFixture(body string) string {
	hash := blake3.Sum256([]byte(body))
	entry, _ := json.Marshal(map[string]any{"type": "entry", "path": "data/file", "kind": "file", "size": len(body), "contentHash": hex.EncodeToString(hash[:]), "mode": 0600})
	return "{\"type\":\"header\",\"schemaVersion\":1,\"contentHashAlgorithm\":\"blake3-256\",\"repoID\":\"repo\",\"revisionID\":\"revision\"}\n" + `{"type":"entry","path":"data","kind":"directory","mode":448}` + "\n" + string(entry) + "\n" + `{"type":"footer","entryCount":2,"complete":true}` + "\n"
}
func TestIndependentReadbackDetectsTamperingMissingAndUnexpectedFiles(t *testing.T) {
	dir := t.TempDir()
	if e := os.Mkdir(filepath.Join(dir, "data"), 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(dir, "data/file")
	if e := os.WriteFile(file, []byte("retained"), 0600); e != nil {
		t.Fatal(e)
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	check := func() error {
		_, e := VerifyRestored(context.Background(), strings.NewReader(manifestFixture("retained")), root, "repo", "revision")
		return e
	}
	if e = check(); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(file, []byte("tampered"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = check(); e == nil {
		t.Fatal("changed content passed")
	}
	if e = os.Remove(file); e != nil {
		t.Fatal(e)
	}
	if e = check(); e == nil {
		t.Fatal("missing file passed")
	}
	if e = os.WriteFile(file, []byte("retained"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "extra"), []byte("unexpected"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = check(); e == nil {
		t.Fatal("unmanifested data passed")
	}
}
func TestManifestIdentityCompletenessAndContainedPathsAreRequired(t *testing.T) {
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	for _, raw := range []string{strings.Replace(manifestFixture("x"), `"repoID":"repo"`, `"repoID":"other"`, 1), strings.Replace(manifestFixture("x"), `"path":"data"`, `"path":"../outside"`, 1), `{"type":"footer","complete":true,"entryCount":0}`, strings.Split(manifestFixture("x"), "\n")[0]} {
		if _, e = VerifyRestored(context.Background(), strings.NewReader(raw), root, "repo", "revision"); e == nil {
			t.Fatal("invalid manifest passed")
		}
	}
}
