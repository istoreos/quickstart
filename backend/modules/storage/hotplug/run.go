package hotplug

import (
	"context"
	"errors"
)

// Coordinator ties one mask lifetime to every parent touched by a write plan.
type Coordinator interface {
	BeginHotplugMasks(context.Context, []string) (context.Context, func() error, error)
}

func (Native) BeginHotplugMasks(ctx context.Context, parents []string) (context.Context, func() error, error) {
	guarded, mask, err := BeginMasks(ctx, parents)
	if err != nil {
		return ctx, nil, err
	}
	return guarded, mask.Close, nil
}

func RunMasked(ctx context.Context, coordinator Coordinator, parent string, run func(context.Context) error) error {
	return RunMaskedParents(ctx, coordinator, []string{parent}, run)
}

func RunMaskedParents(ctx context.Context, coordinator Coordinator, parents []string, run func(context.Context) error) (runErr error) {
	if coordinator == nil {
		return errors.New("HOTPLUG_MASK_UNAVAILABLE")
	}
	if len(parents) == 0 {
		return errors.New("HOTPLUG_MASK_PARENTS_INVALID")
	}
	guarded, release, err := coordinator.BeginHotplugMasks(ctx, append([]string(nil), parents...))
	if err != nil {
		return err
	}
	if guarded == nil || release == nil {
		invalid := errors.New("HOTPLUG_MASK_COORDINATOR_INVALID")
		if release != nil {
			return errors.Join(invalid, release())
		}
		return invalid
	}
	defer func() { runErr = errors.Join(runErr, release()) }()
	return run(guarded)
}
