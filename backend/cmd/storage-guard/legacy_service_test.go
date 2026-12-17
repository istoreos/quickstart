package main

import (
	"reflect"
	"testing"
)

func TestLegacyInitHooksDoNotConsultStorageRegistration(t *testing.T) {
	for _, mode := range []string{"host-check", "host-incus-check", "run"} {
		calls := 0
		handled, err := legacyServiceCommand(mode, []string{"--config-file=/tmp/dockerd/daemon.json"}, func(path string, args, env []string) error {
			calls++
			if path != "/usr/bin/dockerd" || !reflect.DeepEqual(args, []string{"/usr/bin/dockerd", "--config-file=/tmp/dockerd/daemon.json"}) {
				t.Fatal(path, args)
			}
			return nil
		})
		if !handled || err != nil || mode == "run" && calls != 1 || mode != "run" && calls != 0 {
			t.Fatal(mode, handled, err, calls)
		}
	}
}
