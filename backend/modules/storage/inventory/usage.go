package inventory

import (
	"sort"
	"strings"
)

// UsageFact is a sanitized dependency fact for fixed layout transitions. It
// contains no UCI credentials/options; only an opaque hash of mount options.
type UsageFact struct {
	Kind        string `json:"kind"`
	App         string `json:"app,omitempty"`
	Path        string `json:"path,omitempty"`
	UUID        string `json:"uuid,omitempty"`
	Label       string `json:"label,omitempty"`
	Device      string `json:"device,omitempty"`
	DeviceKey   string `json:"deviceKey,omitempty"`
	Target      string `json:"target,omitempty"`
	OptionsHash string `json:"optionsHash,omitempty"`
}

func UsageRevision(facts []UsageFact) string {
	keys := make([]string, 0, len(facts))
	for _, fact := range facts {
		fact.DeviceKey = "" // kernel resolution can disappear after our own delete.
		keys = append(keys, digest(fact))
	}
	sort.Strings(keys)
	return digest(keys)
}
func UUIDMountUsage(uuid, target string) UsageFact {
	return UsageFact{Kind: "fstab", UUID: strings.ToLower(uuid), Target: target, OptionsHash: digest("")}
}
func (c *Collector) usageFacts(paths []appPath, mounts []FstabMount) []UsageFact {
	facts := []UsageFact{}
	for _, path := range paths {
		facts = append(facts, UsageFact{Kind: "app", App: path.app, Path: path.path})
	}
	for _, mount := range mounts {
		fact := UsageFact{Kind: "fstab", UUID: strings.ToLower(mount.UUID), Label: mount.Label, Device: mount.Device, Target: mount.Target, OptionsHash: digest(mount.Options)}
		if host, ok := c.host.(interface{ BlockDeviceKey(string) string }); ok && mount.Device != "" {
			fact.DeviceKey = host.BlockDeviceKey(mount.Device)
		}
		facts = append(facts, fact)
	}
	return facts
}
