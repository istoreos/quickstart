package hotplug

import (
	"context"
	"errors"
	"time"
)

// Coordinator keeps the mask tied to the provider that performs block writes.
// The production providers use BeginMask; test providers can observe the same
// lifetime without mounting the host's hotplug directory.
type Coordinator interface {
	BeginHotplugMask(context.Context, string) (context.Context, func() error, error)
}

// MultiCoordinator fences every parent in a plan while sharing one mask.
type MultiCoordinator interface {
	BeginHotplugMasks(context.Context, []string) (context.Context, func() error, error)
}

func (Native) BeginHotplugMask(ctx context.Context, parent string) (context.Context, func() error, error) {
	guarded, mask, err := BeginMask(ctx, parent)
	if err != nil {
		return ctx, nil, err
	}
	return guarded, mask.Close, nil
}

func (Native) BeginHotplugMasks(ctx context.Context, parents []string) (context.Context, func() error, error) {
	if len(parents) == 0 {
		return ctx, nil, errors.New("HOTPLUG_MASK_PARENTS_INVALID")
	}
	seen := make(map[string]bool, len(parents))
	unique := make([]string, 0, len(parents))
	for _, parent := range parents {
		if !kernelBlockName.MatchString(parent) {
			return ctx, nil, errors.New("HOTPLUG_MASK_PARENT_INVALID")
		}
		if !seen[parent] {
			seen[parent] = true
			unique = append(unique, parent)
		}
	}
	guarded, mask, err := BeginMask(ctx, unique[0])
	if err != nil {
		return ctx, nil, err
	}
	for _, parent := range unique[1:] {
		if err := mask.fence(guarded, parent); err != nil {
			return ctx, nil, errors.Join(err, mask.Close())
		}
	}
	return guarded, func() error {
		cleanup, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		var fenceErr error
		for _, parent := range unique[1:] {
			if fenceErr = mask.fence(cleanup, parent); fenceErr != nil {
				break
			}
		}
		return errors.Join(fenceErr, mask.Close())
	}, nil
}

func RunMasked(ctx context.Context, coordinator Coordinator, parent string, run func(context.Context) error) (runErr error) {
	if coordinator == nil {
		return errors.New("HOTPLUG_MASK_UNAVAILABLE")
	}
	return runMasked(func() (context.Context, func() error, error) {
		return coordinator.BeginHotplugMask(ctx, parent)
	}, run)
}

func RunMaskedParents(ctx context.Context, coordinator Coordinator, parents []string, run func(context.Context) error) error {
	if len(parents) == 0 {
		return errors.New("HOTPLUG_MASK_PARENTS_INVALID")
	}
	if len(parents) == 1 {
		return RunMasked(ctx, coordinator, parents[0], run)
	}
	multi, ok := coordinator.(MultiCoordinator)
	if !ok {
		return errors.New("HOTPLUG_MASK_MULTI_UNAVAILABLE")
	}
	return runMasked(func() (context.Context, func() error, error) {
		return multi.BeginHotplugMasks(ctx, parents)
	}, run)
}

func runMasked(begin func() (context.Context, func() error, error), run func(context.Context) error) (runErr error) {
	guarded, release, err := begin()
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
