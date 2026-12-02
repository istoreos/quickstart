package service

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSharedPolicyFutureFieldsAndMalformedInputRemainUnchanged(t *testing.T) {
	traffic, _ := json.Marshal(emptyTrafficInsightsDocument())
	groups, _ := json.Marshal(emptyDeviceGroupDocument())
	for _, kind := range []string{"traffic", "groups"} {
		base := traffic
		if kind == "groups" {
			base = groups
		}
		nested := []byte(`{"schemaVersion":1,"groups":[],"devicePolicies":{"mac:aa:bb:cc:dd:ee:ff":{"schedules":null,"futureAction":true}}}`)
		if kind == "traffic" {
			nested = []byte(`{"schemaVersion":1,"quotas":{"mac:aa:bb:cc:dd:ee:ff":{"deviceId":"mac:aa:bb:cc:dd:ee:ff","enabled":true,"period":"daily","limitBytes":1024,"action":"block","futureAction":true}}}`)
		}
		for name, raw := range map[string][]byte{
			"root future":      append(append([]byte{}, base[:len(base)-1]...), []byte(",\"futurePolicy\":true}")...),
			"duplicate schema": append(append([]byte{}, base[:len(base)-1]...), []byte(",\"schemaVersion\":1}")...),
			"trailing":         append(append([]byte{}, base...), []byte(" {}")...),
			"nested future":    nested,
			"future schema":    bytes.Replace(base, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":2`), 1),
			"too deep":         []byte(strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34)),
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "state.json")
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				var err error
				if kind == "traffic" {
					_, _, err = newTrafficInsightsFileStore(path).Load()
				} else {
					_, err = newJSONDeviceGroupStore(path).Read(context.Background())
				}
				if err == nil {
					t.Fatal("unsafe document accepted")
				}
				after, _ := os.ReadFile(path)
				if !bytes.Equal(raw, after) {
					t.Fatal("rejected document was changed")
				}
			})
		}
	}
}
func TestSharedPolicyFileReadRejectsOversizeSymlinkAndSpecialFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "state.json")
	if err := os.WriteFile(path, bytes.Repeat([]byte(" "), trafficInsightsBudget+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSharedPolicyFile(path); err == nil {
		t.Fatal("oversized file accepted")
	}
	if err := os.Symlink(path, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := readSharedPolicyFile(filepath.Join(root, "alias")); err == nil {
		t.Fatal("symlink accepted")
	}
	if err := unix.Mkfifo(filepath.Join(root, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSharedPolicyFile(filepath.Join(root, "fifo")); err == nil {
		t.Fatal("FIFO accepted")
	}
	if _, err := readSharedPolicyFile(root); err == nil {
		t.Fatal("directory accepted")
	}
}
func TestSharedPolicyCanonicalVersionStillIgnoresFileWhitespace(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "groups.json")
	document := emptyDeviceGroupDocument()
	raw, _ := json.Marshal(document)
	pretty, _ := json.MarshalIndent(document, "", "  ")
	if err := os.WriteFile(path, pretty, 0600); err != nil {
		t.Fatal(err)
	}
	state, err := newJSONDeviceGroupStore(path).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.Version != versionDeviceGroups(raw) {
		t.Fatal("Go canonical version changed")
	}
	// Legacy traffic nil maps are normalized; missing files still mean empty data.
	path = filepath.Join(root, "traffic.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := newTrafficInsightsFileStore(path).Load()
	if err != nil || loaded.Hourly == nil || loaded.QuotaRuntime == nil {
		t.Fatal("legacy normalization changed", err)
	}
	if _, _, err := newTrafficInsightsFileStore(filepath.Join(root, "missing")).Load(); err != nil {
		t.Fatal(err)
	}
}
