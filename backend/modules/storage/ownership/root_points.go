package ownership

import (
	"encoding/json"
	"errors"
	"regexp"
)

const RootRecoveryPath = "/overlay/upper/etc/quickstart/storage/root-points.json"

type RootPointClaim struct {
	ID, SnapshotUUID, State, FreezeState, DeletionState string
	RootTaskID, DeletionTaskID                          string
	Pool                                                Pool
	Volume                                              Volume
}

var rootPointID = regexp.MustCompile(`^[a-f0-9]{32}$`)

// A narrow inventory projection of the owning recovery store. It grants no
// operation: actual snapshot metadata must independently match every identity.
func RootPointClaims(raw []byte) ([]RootPointClaim, error) {
	var state struct {
		Version int `json:"version"`
		Records []struct {
			Point        struct{ ID, Owner, SourceID, Scope, State string } `json:"point"`
			Pool         Pool                                               `json:"pool"`
			Volume       Volume                                             `json:"volume"`
			SnapshotUUID string                                             `json:"snapshotUuid"`
			FreezeState  string                                             `json:"freezeState"`
			Deletion     *struct {
				TaskID string `json:"taskId"`
				State  string `json:"state"`
			} `json:"deletion"`
			Root *struct {
				TaskID string `json:"taskId"`
			} `json:"root"`
		} `json:"records"`
	}
	if len(raw) > 512*1024 || json.Unmarshal(raw, &state) != nil || state.Version != 1 || state.Records == nil || len(state.Records) > 128 {
		return nil, errors.New("ROOT_RECOVERY_STATE_INVALID")
	}
	seen := map[string]bool{}
	claims := []RootPointClaim{}
	for _, r := range state.Records {
		if !rootPointID.MatchString(r.Point.ID) || seen[r.Point.ID] || r.Point.Owner != "system" || r.Point.Scope != "root_overlay" || r.Point.SourceID != r.Volume.ID || r.Root == nil || !sandboxDigest.MatchString(r.Root.TaskID) || r.SnapshotUUID != "" && !recoveryUUID.MatchString(r.SnapshotUUID) || r.Volume.Purpose != "generic" || r.Volume.Initialization != "raw" || (SandboxRoot{Pool: r.Pool}).LoopSource() || (Registry{Version: 1, Pools: []Pool{r.Pool}, Volumes: []Volume{r.Volume}}).Validate() != nil {
			return nil, errors.New("ROOT_RECOVERY_CLAIM_INVALID")
		}
		switch r.Point.State {
		case "preparing", "available", "unverified", "used", "deleted", "failed":
		default:
			return nil, errors.New("ROOT_RECOVERY_POINT_STATE_INVALID")
		}
		switch r.FreezeState {
		case "starting", "held", "unconfirmed", "released", "recovered", "released-unconfirmed", "boot-recovered", "rejected":
		default:
			return nil, errors.New("ROOT_RECOVERY_FREEZE_INVALID")
		}
		seen[r.Point.ID] = true
		deletionState := ""
		if r.Deletion != nil {
			if !sandboxDigest.MatchString(r.Deletion.TaskID) || r.Deletion.State != "pending" && r.Deletion.State != "unknown" && r.Deletion.State != "done" && r.Deletion.State != "retained" || r.Deletion.State == "done" && r.Point.State != "deleted" && r.Point.State != "used" {
				return nil, errors.New("ROOT_RECOVERY_DELETE_CLAIM_INVALID")
			}
			deletionState = r.Deletion.State
		}
		deletionTaskID := ""
		if r.Deletion != nil {
			deletionTaskID = r.Deletion.TaskID
		}
		claims = append(claims, RootPointClaim{ID: r.Point.ID, SnapshotUUID: r.SnapshotUUID, State: r.Point.State, FreezeState: r.FreezeState, DeletionState: deletionState, RootTaskID: r.Root.TaskID, DeletionTaskID: deletionTaskID, Pool: r.Pool, Volume: r.Volume})
	}
	return claims, nil
}
