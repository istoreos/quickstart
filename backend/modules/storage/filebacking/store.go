// Package filebacking owns trusted identities for production file-backed disks.
// It has no inventory dependency: the collector can verify a loop without a cycle.
package filebacking

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"regexp"
)

const RegistryPath = "/etc/quickstart/storage/file-images.json"
const Attribute = "user.quickstart.image-id"
const MinBytes uint64 = 32 * 1024 * 1024
const MaxBytes uint64 = 64 * 1024 * 1024 * 1024

var IDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

type Carrier struct {
	ResourceID string   `json:"resourceId"`
	Identity   string   `json:"identity"`
	UUID       string   `json:"uuid"`
	MountPoint string   `json:"mountPoint"`
	MountRoot  string   `json:"mountRoot"`
	Ancestry   []string `json:"ancestry"`
	RootInode  uint64   `json:"rootInode,string"`
}
type Image struct {
	Filesystems []string `json:"filesystems,omitempty"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Purpose     string   `json:"purpose"`
	Path        string   `json:"path"`
	Bytes       string   `json:"bytes"`
	Inode       uint64   `json:"inode,string"`
	ParentInode uint64   `json:"parentInode,string"`
	Carrier     Carrier  `json:"carrier"`
	Created     bool     `json:"created"`
	ReadOnly    bool     `json:"readOnly"`
	AutoAttach  bool     `json:"autoAttach"`
	Phase       string   `json:"phase"`
	LastError   string   `json:"lastError,omitempty"`
}
type State struct {
	Version int              `json:"version"`
	Images  map[string]Image `json:"images"`
}
type Store struct{ Path string }

func (s Store) Load() (State, []byte, error) {
	st := State{Version: 1, Images: map[string]Image{}}
	raw, e := (statefile.Store{Path: s.Path, Limit: 256 * 1024}).Load(&st)
	if e != nil {
		return st, nil, e
	}
	if st.Version != 1 || st.Images == nil || len(st.Images) > 128 {
		return st, nil, errors.New("LOOP_REGISTRY_INVALID: 镜像登记损坏或超出数量限制")
	}
	for id, image := range st.Images {
		if !IDPattern.MatchString(id) || image.ID != id || image.Name == "" || (image.Purpose != "test" && image.Purpose != "data") {
			return st, nil, errors.New("LOOP_REGISTRY_INVALID")
		}
	}
	return st, raw, nil
}
func (s Store) Save(st State, previous []byte) ([]byte, error) {
	return (statefile.Store{Path: s.Path, Limit: 256 * 1024}).Save(st, previous)
}
