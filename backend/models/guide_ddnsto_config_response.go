package models

// swagger:model guideDdnstoConfigResponse
type GuideDdnstoConfigResponse struct {

	// error
	Error ResponseError `json:"error,omitempty"`

	// result
	Result *GuideDdnstoConfigResponseResult `json:"result,omitempty"`

	// scope
	Scope ResponseScope `json:"scope,omitempty"`

	// success
	Success ResponseSuccess `json:"success,omitempty"`
}

// swagger:model GuideDdnstoConfigResponseResult
type GuideDdnstoConfigResponseResult struct {

	// ddnsto_deviceId
	DeviceID string         `json:"deviceId,omitempty"`
	Runtime  *DdnstoRuntime `json:"runtime,omitempty"`

	// net_addr
	NetAddr string `json:"netAddr,omitempty"`
}

// DdnstoRuntime exposes only local state and service endpoints, never credentials.
type DdnstoRuntime struct {
	InstalledPluginIDs []string              `json:"installedPluginIds"`
	DiscoveryError     string                `json:"discoveryError,omitempty"`
	Installed          bool                  `json:"installed"`
	Enabled            bool                  `json:"enabled"`
	Running            bool                  `json:"running"`
	Target             string                `json:"target"`
	Draft              string                `json:"draft"`
	Targets            []DdnstoServiceTarget `json:"targets"`
}
type DdnstoServiceTarget struct {
	SeparateRPC  bool   `json:"separateRpc,omitempty"`
	ConfigURL    string `json:"configUrl,omitempty"`
	Warning      string `json:"warning,omitempty"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	LocalAddress string `json:"localAddress"`
	Running      bool   `json:"running"`
}
