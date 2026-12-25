package ownership

import (
	"encoding/json"
	"errors"
)

const RootMaintenancePath = "/overlay/upper/etc/quickstart/storage/root-maintenance.json"

// Protection only, never permission to mutate or to mount a reserved root.
type MaintenanceReservation struct {
	Version            int         `json:"version"`
	TaskID             string      `json:"taskId"`
	Action             string      `json:"action"`
	Root               SandboxRoot `json:"root"`
	Phase              string      `json:"phase"`
	PointHistoryDigest string      `json:"pointHistoryDigest"`
	BeforeBootID       string      `json:"beforeBootId"`
	ObservedBootID     string      `json:"observedBootId"`
}

func DecodeMaintenanceReservation(raw []byte) (MaintenanceReservation, error) {
	var r MaintenanceReservation
	if len(raw) > 96*1024 || json.Unmarshal(raw, &r) != nil || r.Version != 1 || !sandboxDigest.MatchString(r.TaskID) || !sandboxDigest.MatchString(r.PointHistoryDigest) || r.TaskID == r.Root.TaskID || r.Root.Validate() != nil || r.Action != "exit" && r.Action != "reenter" && r.Action != "release" && r.Action != "reset" && r.Action != "commit" || (r.Action == "exit" || r.Action == "reset" || r.Action == "commit") && r.Root.Phase != "active" || (r.Action == "reenter" || r.Action == "release") && r.Root.Phase != "exited" {
		return r, errors.New("SANDBOX_MAINTENANCE_RESERVATION_UNKNOWN")
	}
	switch r.Phase {
	case "requested", "armed", "done", "failed":
		return r, nil
	}
	return r, errors.New("SANDBOX_MAINTENANCE_RESERVATION_PHASE_UNKNOWN")
}

// A completed release is the sole exception to the reservation. Callers must
// load both byte strings through trusted stores, not arbitrary host reads.
func MaintenanceReleaseCompleted(rawIntent, rawTask []byte) (bool, error) {
	r, err := DecodeMaintenanceReservation(rawIntent)
	if err != nil {
		return false, err
	}
	if r.Action != "release" || r.Phase != "done" {
		return false, nil
	}
	if !sandboxUUID.MatchString(r.BeforeBootID) || !sandboxUUID.MatchString(r.ObservedBootID) {
		return false, errors.New("SANDBOX_RELEASE_OBSERVATION_INVALID")
	}
	var task struct {
		ID, State string
		Plan      struct {
			Request struct {
				Action           string
				Targets          []struct{ ID, Mode string }
				RootSandboxClaim json.RawMessage
				MountBindings    json.RawMessage
				Parameters       struct {
					Action, BeforeBootID, PointHistoryDigest, ExitTaskID, StartupDigest, ControlDigest, RegistryDigest, MaintenanceDigest string
					Root                                                                                                                  SandboxRoot
				}
			}
		}
		Response struct{ Action, State, BootID, RootTaskID, ResourceID, FSUUID string }
	}
	if len(rawTask) > 512*1024 || json.Unmarshal(rawTask, &task) != nil || task.ID != r.TaskID {
		return false, errors.New("SANDBOX_RELEASE_TASK_UNKNOWN")
	}
	if task.State != "succeeded" {
		return false, nil
	}
	p, request, response := task.Plan.Request.Parameters, task.Plan.Request, task.Response
	if request.Action != "root-sandbox-release" || len(request.Targets) != 1 || request.Targets[0].ID != "lv:"+r.Root.Volume.UUID || request.Targets[0].Mode != "maintain" || len(request.RootSandboxClaim) != 0 || len(request.MountBindings) != 0 || p.Action != "release" || p.Root != r.Root || p.BeforeBootID != r.BeforeBootID || p.PointHistoryDigest != r.PointHistoryDigest || !sandboxDigest.MatchString(p.ExitTaskID) || !sandboxDigest.MatchString(p.StartupDigest) || !sandboxDigest.MatchString(p.ControlDigest) || !sandboxDigest.MatchString(p.RegistryDigest) || !sandboxDigest.MatchString(p.MaintenanceDigest) || response.Action != "release" || response.State != "off" || response.BootID != r.ObservedBootID || response.RootTaskID != r.Root.TaskID || response.ResourceID != "lv:"+r.Root.Volume.UUID || response.FSUUID != r.Root.Volume.FSUUID {
		return false, errors.New("SANDBOX_RELEASE_RESULT_UNKNOWN")
	}
	return true, nil
}
