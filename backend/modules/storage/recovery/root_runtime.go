package recovery

import "github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"

const rootRuntimeProtocol = sandboxboot.RuntimeProtocol
const rootRuntimeUnverified = "ROOT_RECOVERY_RUNTIME_UNVERIFIED: 此点的管理组件恢复能力尚未核实；保留原点，仅可核对或删除"

// An alias preserves every persisted creation-time field and protocol.
type RootPointRuntime = sandboxboot.RuntimeIdentity

func validRootRuntime(p SystemPoint) bool {
	if p.Runtime == nil {
		return true
	}
	return p.Root != nil && p.Point.Consistency == "filesystem" && p.Runtime.Valid()
}

type rootRuntimePaths struct{ backend, self, guard, service, web, startup string }

func currentRootRuntime() (RootPointRuntime, error) { return sandboxboot.CurrentRuntime() }
func captureRootRuntime(p rootRuntimePaths) (RootPointRuntime, error) {
	return sandboxboot.InspectRuntimeFiles(sandboxboot.RuntimePaths{Backend: p.backend, Self: p.self, Guard: p.guard, Service: p.service, Web: p.web, Startup: p.startup})
}
