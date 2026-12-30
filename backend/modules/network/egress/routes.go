package egress

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/julienschmidt/httprouter"
)

var defaultService = &Service{}

func Default() *Service { return defaultService }

// The system network owner publishes logical WAN identity and is the only
// writer of fw4/ip-rule state. LightHost and Docker Manager only send source
// identity and a chosen WAN ID through an authenticated, versioned plan.
func RegisterRoutes(router *httprouter.Router, service *Service) {
	const base = "/cgi-bin/luci/istore/network/egress/v1/"
	httpapi.GetJSON(router, base+"status/", func(ctx context.Context, _ *http.Request) (any, error) {
		return service.Read(ctx)
	})
	httpapi.PostJSON(router, base+"plan/", func(ctx context.Context, request *http.Request) (any, error) {
		change, err := decodeChange(request)
		if err != nil {
			return nil, err
		}
		return service.Plan(ctx, change)
	})
	httpapi.PostJSON(router, base+"apply/", func(ctx context.Context, request *http.Request) (any, error) {
		change, err := decodeChange(request)
		if err != nil {
			return nil, err
		}
		return service.Apply(ctx, change)
	})
	httpapi.PostJSON(router, base+"reserve/", func(ctx context.Context, request *http.Request) (any, error) {
		var claim Claim
		if err := decodeStrict(request, &claim); err != nil {
			return nil, err
		}
		return service.Reserve(ctx, claim)
	})
	httpapi.PostJSON(router, base+"release/", func(ctx context.Context, request *http.Request) (any, error) {
		var claim Claim
		if err := decodeStrict(request, &claim); err != nil {
			return nil, err
		}
		return service.Release(ctx, claim)
	})
}

func decodeChange(request *http.Request) (Change, error) {
	var change Change
	if err := decodeStrict(request, &change); err != nil {
		return Change{}, err
	}
	return change, nil
}

func decodeStrict(request *http.Request, value any) error {
	decoder := json.NewDecoder(io.LimitReader(request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("only one JSON object is allowed")
	}
	return nil
}
