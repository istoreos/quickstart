package ownership

import "errors"

// CheckRootPointsIdle reads ownership/freeze/delete facts only. It grants no
// point or root operation, and neither infers snapshot presence nor changes it.
func CheckRootPointsIdle(root SandboxRoot, claims []RootPointClaim) error {
	for _, claim := range claims {
		if claim.Volume.UUID != root.Volume.UUID {
			continue
		}
		if claim.Volume != root.Volume || claim.Pool != root.Pool {
			return errors.New("SANDBOX_MAINTENANCE_POINT_OWNER_CHANGED")
		}
		if claim.DeletionState == "pending" || claim.DeletionState == "unknown" {
			return errors.New("ROOT_DELETE_RESULT_UNKNOWN: 先核对原删除任务，暂停其他沙箱修改")
		}
		switch claim.FreezeState {
		case "starting", "held", "unconfirmed", "released-unconfirmed":
			return errors.New("RECOVERY_FREEZE_UNCONFIRMED: 先核对原恢复点与解冻结果")
		}
	}
	return nil
}
