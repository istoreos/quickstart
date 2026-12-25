package attention

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"os"
	"testing"
)

type noNestedAliasLock struct{}

func (noNestedAliasLock) WithHostLease(context.Context, func(context.Context) error) error {
	return errors.New("nested host lease")
}

func TestCreatedAliasUsesTaskLeaseAndDoesNotOverwriteLaterRename(t *testing.T) {
	s, f, _ := setup(t)
	s.locker = noNestedAliasLock{}
	b := Binding{"disk:a", "serial:PRIVATE"}
	if err := s.InitialAlias(context.Background(), b, "新卷"); err == nil {
		t.Fatal("creation alias accepted without lease")
	}
	file, err := os.CreateTemp("/tmp", "initial-alias-lease-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	ctx := lease.WithLock(context.Background(), file)
	require(t, s.InitialAlias(ctx, b, "新卷"))
	require(t, s.SaveAlias(ctx, b, "用户改名", true))
	require(t, s.InitialAlias(ctx, b, "新卷"))
	state, err := s.State()
	require(t, err)
	if len(state.Aliases) != 1 || state.Aliases[0].Name != "用户改名" {
		t.Fatal(state.Aliases)
	}
	f.o.Snapshot.Resources[0].Identity.Key = "replaced"
	if err = s.InitialAlias(ctx, b, "新卷"); err == nil {
		t.Fatal("alias followed a replaced identity")
	}
}
