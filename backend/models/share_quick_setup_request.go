package models

// ShareQuickSetupRequest is the single idempotent operation used by the
// Quickstart wizard. Existing users are reused without changing their password.
type ShareQuickSetupRequest struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Samba      bool   `json:"samba"`
	Webdav     bool   `json:"webdav"`
	UserName   string `json:"userName"`
	Password   string `json:"password,omitempty"`
	Comment    string `json:"comment,omitempty"`
	Permission string `json:"permission"`
}
