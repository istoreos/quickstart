package models

// swagger:model guideDdnstoRequest
type GuideDdnstoRequest struct {

	// ddnsto token
	VerifyOnly      bool   `json:"verifyOnly,omitempty"`
	PreserveAccount bool   `json:"preserveAccount,omitempty"`
	Token           string `json:"token,omitempty"`
}
