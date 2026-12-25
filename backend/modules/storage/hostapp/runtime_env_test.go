package hostapp

import "testing"

func TestOwnerRuntimeLayoutRequiresBoundStateAndKnownLayout(t *testing.T) {
	base := "LIGHTHOST_CURRENT_LINK=/mnt/data/lighthost/current\nLIGHTHOST_STATE_DIR=/mnt/data/lighthost/state\n"
	for _, tc := range []struct {
		name   string
		raw    string
		layout string
		valid  bool
	}{
		{"legacy", base, "", true},
		{"apk", base + "LIGHTHOST_RUNTIME_LAYOUT=apk\n", "apk", true},
		{"wrong state", "LIGHTHOST_CURRENT_LINK=/mnt/data/lighthost/current\nLIGHTHOST_STATE_DIR=/mnt/other/lighthost/state\n", "", false},
		{"duplicate", base + "LIGHTHOST_STATE_DIR=/mnt/data/lighthost/state\n", "", false},
		{"unknown layout", base + "LIGHTHOST_RUNTIME_LAYOUT=other\n", "", false},
		{"traversal", "LIGHTHOST_CURRENT_LINK=/mnt/data/../lighthost/current\nLIGHTHOST_STATE_DIR=/mnt/data/../lighthost/state\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := parseOwnerRuntime([]byte(tc.raw))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t error=%v", tc.valid, err)
			}
			if tc.valid && (value.state != "/mnt/data/lighthost/state" || value.layout != tc.layout) {
				t.Fatalf("unexpected runtime: %#v", value)
			}
		})
	}
}
