package hostapp

import "errors"

func registrationChanged() error {
	return errors.New("LIGHTHOST_REGISTRATION_INVALID: 配置已变化或旧登记缺少配置校验依据，停止继续旧交接；保留当前配置、全部数据和任务记录，不自动回退。请从 LightHost 原生设置核对")
}
func checkConfiguration(state State, actual string) error {
	if state.ConfigDigest == "" {
		return registrationChanged()
	}
	// Before the dedicated pool is active, the exact UCI file is part of the
	// signed handoff. Afterwards LightHost may change unrelated settings (for
	// example VM availability); the managed data directory and pool are checked
	// separately against the registered identities.
	if state.Phase == "active" && state.Pool != nil {
		return nil
	}
	if actual != state.ConfigDigest {
		return registrationChanged()
	}
	return nil
}
