package inventory

import "strings"

// Source matching is shared by metadata and app references. A mount policy is
// observable before any application consumes its directory; it is not an app.
func (c *Collector) configuredMountMatches(r Resource, mount FstabMount) bool {
	if mount.UUID != "" {
		return r.Kind == "filesystem" && strings.EqualFold(r.Identity.UUID, mount.UUID)
	}
	if mount.Device != "" {
		return r.Kind != "unallocated-range" && r.CurrentPath == c.host.Resolve(mount.Device)
	}
	return mount.Label != "" && r.Kind == "filesystem" && r.Details["label"] == mount.Label
}

func (c *Collector) observeConfiguredMounts(s *Snapshot, mounts []FstabMount) {
	for _, mount := range mounts {
		if mount.Target == "" {
			continue
		}
		matches := []int{}
		filesystems := 0
		for i, resource := range s.Resources {
			if c.configuredMountMatches(resource, mount) {
				matches = append(matches, i)
				if resource.Kind == "filesystem" {
					filesystems++
				}
			}
		}
		for _, i := range matches {
			resource := &s.Resources[i]
			resource.Details = ensure(resource.Details)
			// Multiple sections or possible filesystem sources cannot establish one
			// verified policy, even if a later section happens to use the same target.
			if resource.Details["configuredMount"] != "" || filesystems > 1 {
				resource.Details["fstabState"] = "ambiguous"
			}
			resource.Details["configuredMount"] = mount.Target
			resource.Details["fstabSection"] = mount.Section
			resource.Details["automaticMount"] = "false"
			if mount.Enabled == "1" || mount.Enabled == "true" || mount.Enabled == "yes" || mount.Enabled == "on" {
				resource.Details["automaticMount"] = "true"
			}
		}
	}
}
