package writeguard

import (
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Root resume is an owning workflow, never a generic protected-root bypass.
// The signed request retains only its exact pending LV/FS reservation. Existing
// read-only, kernel protection, freeze, holder and identity checks still run.
func rootResumeScope(s inventory.Snapshot, req Request) (map[string]bool, error) {
	owned := map[string]bool{}
	claim := req.RootSandboxClaim
	if claim == nil {
		return owned, nil
	}
	invalid := func() (map[string]bool, error) {
		return nil, deny("SANDBOX_RESUME_SCOPE_INVALID", "", "只能继续沙箱所属模块的原卷初始化；不能接管其他使用方或正在运行的系统根")
	}
	if req.Action != "root-sandbox-enable" || len(req.Targets) != 1 || req.Targets[0].Mode != "use" || claim.VolumeID == "" || len(claim.TaskID) != 64 {
		return invalid()
	}
	target, ok := s.Resource(req.Targets[0].ID)
	if !ok || target.Kind != "lv" || target.Owner != "system" || target.Details["segtype"] != "thin" || target.Details["systemOwnershipState"] != "verified" || target.Details["systemVolumeID"] != claim.VolumeID {
		return invalid()
	}
	pending := func(r inventory.Resource) bool {
		phase := r.Details["rootSandboxPhase"]
		return r.Details["rootSandboxClaim"] == claim.VolumeID && r.Details["rootSandboxTask"] == claim.TaskID && (phase == "initializing" || phase == "prepared" || phase == "boot-failed")
	}
	if !pending(target) {
		return invalid()
	}
	for _, r := range s.Resources {
		related := r.ID == target.ID || r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == target.ID
		if !related {
			continue
		}
		if !pending(r) {
			return invalid()
		}
		for _, c := range r.Consumers {
			if strings.HasPrefix(c.ID, "app:") && c.ID != "app:sandbox:"+claim.VolumeID {
				return invalid()
			}
		}
		owned[r.ID] = true
	}
	return owned, nil
}
