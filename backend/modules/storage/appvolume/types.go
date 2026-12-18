package appvolume

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}

type Native struct {
	Reader  Reader
	Purpose string
}

type Binding struct {
	ResourceID      string   `json:"resourceId"`
	Identity        string   `json:"identity"`
	UUID            string   `json:"uuid"`
	Ancestry        []string `json:"ancestry"`
	MountPoint      string   `json:"mountPoint"`
	MountRoot       string   `json:"mountRoot"`
	Path            string   `json:"path"`
	FilesystemBytes string   `json:"filesystemBytes"`
	Inode           uint64   `json:"inode,string"`
}
