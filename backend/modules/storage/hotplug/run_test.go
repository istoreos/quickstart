package hotplug

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeMaskCoordinator struct {
	events             *[]string
	startErr, closeErr error
}

type fakeMultiMaskCoordinator struct{ fakeMaskCoordinator }

func (f fakeMultiMaskCoordinator) BeginHotplugMasks(ctx context.Context, parents []string) (context.Context, func() error, error) {
	for _, parent := range parents {
		*f.events = append(*f.events, "fence-before:"+parent)
	}
	if f.startErr != nil {
		return ctx, nil, f.startErr
	}
	return ctx, func() error {
		for _, parent := range parents {
			*f.events = append(*f.events, "fence-after:"+parent)
		}
		return f.closeErr
	}, nil
}

func (f fakeMaskCoordinator) BeginHotplugMask(ctx context.Context, parent string) (context.Context, func() error, error) {
	*f.events = append(*f.events, "begin:"+parent)
	if f.startErr != nil {
		return ctx, nil, f.startErr
	}
	return ctx, func() error { *f.events = append(*f.events, "close"); return f.closeErr }, nil
}

func TestRunMaskedClosesAfterSuccessAndFailure(t *testing.T) {
	for _, failure := range []bool{false, true} {
		events := []string{}
		coordinator := fakeMaskCoordinator{events: &events}
		err := RunMasked(context.Background(), coordinator, "loop7", func(context.Context) error {
			events = append(events, "write")
			if failure {
				return errors.New("write failed")
			}
			return nil
		})
		if got := strings.Join(events, ","); got != "begin:loop7,write,close" || (err != nil) != failure {
			t.Fatalf("failure=%v events=%s err=%v", failure, got, err)
		}
	}
}

func TestRunMaskedPropagatesCloseFailure(t *testing.T) {
	events := []string{}
	err := RunMasked(context.Background(), fakeMaskCoordinator{events: &events, closeErr: errors.New("fence failed")}, "loop7", func(context.Context) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "fence failed") {
		t.Fatalf("lost close failure: %v", err)
	}
}

func TestRunMaskedParentsFencesAllParentsAndClosesOnFailure(t *testing.T) {
	for _, failWrite := range []bool{false, true} {
		events := []string{}
		coordinator := fakeMultiMaskCoordinator{fakeMaskCoordinator{events: &events}}
		err := RunMaskedParents(context.Background(), coordinator, []string{"loop7", "loop8"}, func(context.Context) error {
			events = append(events, "write")
			if failWrite {
				return errors.New("write failed")
			}
			return nil
		})
		if got := strings.Join(events, ","); got != "fence-before:loop7,fence-before:loop8,write,fence-after:loop7,fence-after:loop8" || (err != nil) != failWrite {
			t.Fatalf("failWrite=%v events=%s err=%v", failWrite, got, err)
		}
	}
}

func TestRunMaskedParentsRequiresMultiCoordinatorBeforeWrite(t *testing.T) {
	events := []string{}
	err := RunMaskedParents(context.Background(), fakeMaskCoordinator{events: &events}, []string{"loop7", "loop8"}, func(context.Context) error {
		events = append(events, "write")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "HOTPLUG_MASK_MULTI_UNAVAILABLE") || len(events) != 0 {
		t.Fatalf("multi target write was not blocked: events=%v err=%v", events, err)
	}
}
