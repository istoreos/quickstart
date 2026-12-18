package execution

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"testing"
)

func TestOwningStartupMountUsesSameHostLeaseAndReleasesIt(t *testing.T) {
	dir := t.TempDir()
	a, b := New(nil, dir), New(nil, dir)
	err := a.WithHostLease(context.Background(), func(ctx context.Context) error {
		if !lease.Held(ctx) {
			t.Fatal("owning startup did not receive lease")
		}
		if err := b.WithHostLease(ctx, func(context.Context) error { t.Fatal("concurrent storage operation entered"); return nil }); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.WithHostLease(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal("startup left host busy", err)
	}
	history, err := a.List()
	if err != nil || len(history) != 0 {
		t.Fatal("startup mount created or replayed a UI task", history, err)
	}
}
