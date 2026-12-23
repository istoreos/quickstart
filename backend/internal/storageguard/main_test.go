package storageguard

import "testing"

func TestCommandRejectsMissingAndExtraArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"block-hotplug", "extra"},
		{"hotplug-ready", "/", "extra"},
		{"hotplug-ready", "relative"},
	} {
		code, err := run(args)
		if code != 2 || err == nil {
			t.Fatalf("args=%q: code=%d err=%v", args, code, err)
		}
	}
}
