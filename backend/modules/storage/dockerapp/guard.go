package dockerapp

import (
	"context"
	"errors"
)

// GuardCheck is an admission check for QuickStart's own explicit start only.
// Native service boot/restart never calls it.
func GuardCheck(ctx context.Context, store Store, native Native) error {
	state, raw, err := store.Load()
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return errors.New("DOCKER_REGISTRATION_MISSING")
	}
	cfg, err := native.Configuration(ctx)
	if err != nil {
		return err
	}
	if err = configurationMatches(state, cfg); err != nil {
		return err
	}
	if state.Phase != "active" && state.Phase != "starting" {
		return errors.New("DOCKER_MIGRATION_INCOMPLETE: QuickStart 旧迁移未完成，请核对原任务")
	}
	_, err = native.Check(ctx, state.Parameters.Target, false)
	return err
}
