package models

// swagger:model QuickstartConfigRequest
type QuickstartConfigRequest struct {

	// Snapshot supplied when updating the shared DDNSTO draft.
	ExpectedDraft *string `json:"expectedDraft,omitempty"`

	// key
	Key string `json:"key,omitempty"`

	// type
	// Enum: [list option]
	Type string `json:"type,omitempty"`

	// values
	Values []string `json:"values"`
}
