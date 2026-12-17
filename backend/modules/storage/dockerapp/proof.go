package dockerapp

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"path/filepath"
)

func firstParent(r inventory.Resource) string {
	if len(r.Parents) != 1 {
		return ""
	}
	return r.Parents[0]
}

func proof(s inventory.Snapshot, id, path, mountPoint, mountRoot string, target bool) (Binding, error) {
	return appvolume.Proof(s, id, path, mountPoint, mountRoot, target, "docker")
}
func checkProof(s inventory.Snapshot, b Binding, target bool) error {
	return appvolume.CheckProof(s, b, target, "docker")
}
func filesystemAt(s inventory.Snapshot, path string) (inventory.Resource, error) {
	best := inventory.Resource{}
	length := 0
	for _, r := range s.Resources {
		if r.Kind != "filesystem" {
			continue
		}
		for _, mount := range r.Mounts {
			if appmount.Within(path, mount) && len(mount) > length {
				best = r
				length = len(mount)
			}
		}
	}
	if length == 0 {
		return best, errors.New("DOCKER_SOURCE_NOT_MOUNTED")
	}
	return best, nil
}
func separate(a, b string) bool {
	return !appmount.Within(a, b) && !appmount.Within(b, a) && filepath.Clean(a) == a && filepath.Clean(b) == b
}
