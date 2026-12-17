package ownership

import (
	"encoding/json"
	"errors"
)

const RootRestorePath = "/overlay/upper/etc/quickstart/storage/root-restore.json"

type RestoreReservation struct {
	Version int         `json:"version"`
	TaskID  string      `json:"taskId"`
	Root    SandboxRoot `json:"root"`
	Phase   string      `json:"phase"`
}

// Protection-only projection. The boot owner validates the full record. This
// projection can reserve a known root or block unknown application state; it
// never grants an operation, interprets copy success, or discards a reservation.
func DecodeRestoreReservation(raw []byte) (RestoreReservation, error) {
	var r RestoreReservation
	if len(raw) > 96*1024 || json.Unmarshal(raw, &r) != nil || r.Version != 1 || !sandboxDigest.MatchString(r.TaskID) || r.TaskID == r.Root.TaskID || r.Root.Validate() != nil || r.Root.Phase != "active" {
		return r, errors.New("ROOT_RESTORE_RESERVATION_UNKNOWN")
	}
	switch r.Phase {
	case "requested", "writing", "copied", "boot-verified", "cleanup-pending", "done", "interrupted", "rejected":
		return r, nil
	}
	return r, errors.New("ROOT_RESTORE_RESERVATION_PHASE_UNKNOWN")
}
