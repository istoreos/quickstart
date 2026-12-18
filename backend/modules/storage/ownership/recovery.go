package ownership

import (
	"encoding/json"
	"errors"
	"regexp"
)

const RecoveryPath = "/etc/quickstart/storage/system-points.json"

var recoveryUUID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// FreezeProtection is a narrow inventory projection, independent of command
// implementations. Bad metadata is unknown, never evidence that a volume is
// safe to mutate or start an application on.
func FreezeProtection(raw []byte) (map[string]string, error) {
	var state struct {
		Version int `json:"version"`
		Records []struct {
			Volume      Volume `json:"volume"`
			FreezeState string `json:"freezeState"`
		} `json:"records"`
	}
	if len(raw) > 512*1024 || json.Unmarshal(raw, &state) != nil || state.Version != 1 || state.Records == nil || len(state.Records) > 128 {
		return nil, errors.New("RECOVERY_FREEZE_STATE_INVALID")
	}
	result := map[string]string{}
	for _, record := range state.Records {
		if !recoveryUUID.MatchString(record.Volume.UUID) {
			return nil, errors.New("RECOVERY_FREEZE_VOLUME_INVALID")
		}
		switch record.FreezeState {
		case "starting", "held", "unconfirmed":
			result[record.Volume.UUID] = "unconfirmed"
		case "", "released", "rejected", "recovered", "released-unconfirmed", "boot-recovered":
		default:
			return nil, errors.New("RECOVERY_FREEZE_PHASE_INVALID")
		}
	}
	return result, nil
}
