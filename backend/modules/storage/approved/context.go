// Package approved carries an already signed and admitted storage request into
// the provider. Providers must bind the original approval, never approve a new
// disk merely because it now occupies the same pathname.
package approved

import (
	"context"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Binding struct {
	Request writeguard.Request
	Check   writeguard.Check
	Reader  Reader
}
type key struct{}

func With(ctx context.Context, request writeguard.Request, check writeguard.Check, reader Reader) context.Context {
	return context.WithValue(ctx, key{}, Binding{Request: request, Check: check, Reader: reader})
}
func From(ctx context.Context) (Binding, bool) {
	binding, ok := ctx.Value(key{}).(Binding)
	return binding, ok && binding.Reader != nil
}
