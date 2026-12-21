package dockerapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDockerDataLayoutRecognizesBothImageStores(t *testing.T) {
	for _, tc := range []struct {
		name, imagePath, driver string
		want                    bool
	}{
		{name: "classic overlay2", imagePath: "image/overlay2", driver: "overlay2", want: true},
		{name: "managed containerd overlayfs", imagePath: "containerd/daemon/io.containerd.snapshotter.v1.overlayfs", driver: "overlayfs", want: true},
		{name: "old store cannot be switched into overlayfs", imagePath: "image/overlay2", driver: "overlayfs"},
		{name: "incomplete data root", imagePath: "containerd/daemon/io.containerd.snapshotter.v1.native", driver: "overlayfs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range []string{tc.imagePath, "containers", "volumes"} {
				if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			f, err := os.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if got := dockerDataLayout(f, tc.driver); got != tc.want {
				t.Fatalf("Docker layout recognized=%t, want %t", got, tc.want)
			}
		})
	}
}
