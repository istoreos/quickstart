package storage

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/models"
)

// Generated models own the HTTP shape. Existing domain types retain validation,
// signatures and execution. Preserve each route's original decoding strictness.
func decodeStorageModel[Wire, Domain any](r *http.Request) (Domain, error) {
	wire, err := decodeStorage[Wire](r)
	if err != nil {
		var zero Domain
		return zero, err
	}
	return storageDomain[Domain](wire, true)
}

func decodeCompatibleStorageModel[Wire, Domain any](r *http.Request) (Domain, error) {
	wire, err := httpapi.DecodeJSON[Wire](r)
	if err != nil {
		var zero Domain
		return zero, err
	}
	return storageDomain[Domain](wire, false)
}

func storageDomain[Domain any](wire any, strict bool) (Domain, error) {
	var domain Domain
	raw, err := json.Marshal(wire)
	if err != nil {
		return domain, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if strict {
		decoder.DisallowUnknownFields()
	}
	err = decoder.Decode(&domain)
	return domain, err
}

// Keep domain response values intact: plans and task results must not be
// normalized through a second business model before reaching the caller.
func storageResponse(value any) models.StorageSuccessResponse {
	return models.StorageSuccessResponse{Success: 0, Result: value}
}

// RAID's ticket binds the exact nested legacy body bytes, including spacing.
func storageRaw(value *json.RawMessage) json.RawMessage {
	if value == nil {
		return nil
	}
	return *value
}
