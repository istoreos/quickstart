package models

// ShareRuntimeConfig contains only the common service switches exposed by
// Quickstart. Ports, anonymous access and compatibility remain LuCI settings.
type ShareRuntimeConfig struct {
	Enabled bool `json:"enabled"`
	Samba   bool `json:"samba"`
	Webdav  bool `json:"webdav"`
}

type ShareRuntimeResponse struct {
	Result *ShareRuntimeConfig `json:"result,omitempty"`
}
