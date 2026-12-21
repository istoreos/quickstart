package dockerapp

import "testing"

func TestContainerdGeneratedConfigPaths(t *testing.T) {
	for _, tc := range []struct {
		name, config, root string
	}{
		{name: "managed", config: "version = 2\nroot = '/overlay/upper/opt/docker/containerd/daemon'\nstate = '/var/run/docker/containerd/daemon'\nimports = []\n[grpc]\naddress = 'socket'\n", root: "/overlay/upper/opt/docker/containerd/daemon"},
		{name: "external import", config: "root = '/overlay/upper/opt/docker/containerd/daemon'\nstate = '/var/run/docker/containerd/daemon'\nimports = ['/etc/containerd/other.toml']\n"},
		{name: "duplicate root", config: "root = '/overlay/upper/opt/docker/containerd/daemon'\nroot = '/var/lib/containerd'\nstate = '/var/run/docker/containerd/daemon'\n"},
		{name: "escaped path", config: "root = '/overlay/upper/opt/docker/containerd/daemon\\foo'\nstate = '/var/run/docker/containerd/daemon'\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, state := containerdConfigPaths([]byte(tc.config))
			if root != tc.root || tc.root != "" && state != "/var/run/docker/containerd/daemon" {
				t.Fatalf("got root=%q state=%q", root, state)
			}
		})
	}
}
