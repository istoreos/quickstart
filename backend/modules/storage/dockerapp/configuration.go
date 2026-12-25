package dockerapp

import (
	"context"
	"errors"
)

func registrationChanged() error {
	return errors.New("DOCKER_REGISTRATION_INVALID: 配置已变化或旧登记缺少配置校验依据，停止继续旧任务；保留当前配置、全部数据和任务记录，不自动回退。请核对原生 Docker 设置")
}

func configurationMatches(state State, cfg Runtime) error {
	path, want := state.Parameters.Source.Path, state.Parameters.Runtime.ConfigDigest
	if afterSwitch(state.Phase) && state.Phase != "switching" {
		path, want = state.Parameters.Target.Path, state.ConfiguredDigest
	}
	// A switching checkpoint can retry from the unchanged source. If a crash
	// happened after the switch but before recording its digest, require review.
	if want == "" || cfg.Path != path || cfg.ConfigDigest != want {
		return registrationChanged()
	}
	return nil
}
func (s *Service) checkConfiguration(ctx context.Context, state State) error {
	cfg, err := s.provider.Configuration(ctx)
	if err != nil {
		return err
	}
	return configurationMatches(state, cfg)
}
