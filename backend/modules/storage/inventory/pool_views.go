package inventory

import "strings"

// LVM exposes a read-only public pool device when its first thin LV activates.
// It is a view of the same LV UUID, not another allocatable volume. The actual
// thin target (-tpool UUID) remains authoritative for write eligibility/health.
func (c *Collector) poolViews(s *Snapshot) {
	remove := map[string]string{}
	for i := range s.Resources {
		pool := &s.Resources[i]
		if pool.Kind != "thin-pool" || !strings.HasSuffix(pool.Details["dmUUID"], "-tpool") {
			continue
		}
		base := strings.TrimSuffix(pool.Details["dmUUID"], "-tpool")
		for _, view := range s.Resources {
			if view.Kind != "lv" || (view.Details["dmUUID"] != base && view.Details["dmUUID"] != base+"-pool") || !view.ReadOnly || view.Protected || view.Filesystem != "" || len(view.Mounts) != 0 || len(view.Consumers) != 0 || len(view.Parents) != 1 || view.Parents[0] != pool.ID {
				continue
			}
			pool.Details["poolViewPath"] = view.CurrentPath
			consumers := []Consumer{}
			for _, consumer := range pool.Consumers {
				if consumer.ID != "holder:"+view.Details["kernelName"] {
					consumers = append(consumers, consumer)
				}
			}
			pool.Consumers = consumers
			remove[view.ID] = pool.ID
		}
	}
	if len(remove) == 0 {
		return
	}
	resources := make([]Resource, 0, len(s.Resources))
	for _, r := range s.Resources {
		if _, skip := remove[r.ID]; skip {
			continue
		}
		for i, parent := range r.Parents {
			if replacement, ok := remove[parent]; ok {
				r.Parents[i] = replacement
			}
		}
		resources = append(resources, r)
	}
	s.Resources = resources
}
