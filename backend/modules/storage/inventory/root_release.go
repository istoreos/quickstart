package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

// Only a trusted persisted intent AND its successful original result can drop
// the reservation. Raw fixture/host reads can reserve, never grant release.
func (SystemHost) RootMaintenanceReleased(expected []byte) (bool, error) {
	var intent json.RawMessage
	actual, err := (statefile.Store{Path: ownership.RootMaintenancePath, Limit: 96 * 1024}).Load(&intent)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(actual, expected) {
		return false, errors.New("SANDBOX_RELEASE_INTENT_CHANGED")
	}
	r, err := ownership.DecodeMaintenanceReservation(actual)
	if err != nil {
		return false, err
	}
	var task json.RawMessage
	rawTask, err := (statefile.Store{Path: filepath.Join(filepath.Dir(ownership.RootMaintenancePath), "tasks", r.TaskID+".json"), Limit: 512 * 1024}).Load(&task)
	if err != nil {
		return false, err
	}
	complete, err := ownership.MaintenanceReleaseCompleted(actual, rawTask)
	if err != nil || !complete {
		return false, err
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return false, err
	}
	// A later separately initialized sandbox has a new stable owner. An old
	// release must neither reserve its former volume nor override that owner.
	return root == nil || root.TaskID != r.Root.TaskID, nil
}
