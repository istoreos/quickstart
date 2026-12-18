package attention

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Export has no arbitrary string field for paths, aliases, output, serials,
// labels or command environments. Hashes are salted with a private random key.
type DiagnosticResource struct {
	Reference string             `json:"reference"`
	Kind      string             `json:"kind"`
	Parents   []string           `json:"parents"`
	State     inventory.State    `json:"state"`
	ReadOnly  bool               `json:"readOnly"`
	Capacity  inventory.Capacity `json:"capacity"`
}
type DiagnosticTask struct {
	Reference string   `json:"reference"`
	State     string   `json:"state"`
	Stages    []string `json:"stages"`
}
type Diagnostic struct {
	Version      int                  `json:"version"`
	GeneratedAt  time.Time            `json:"generatedAt"`
	Architecture string               `json:"architecture"`
	Runtime      string               `json:"runtime"`
	OS           string               `json:"os"`
	Kernel       string               `json:"kernel,omitempty"`
	ReadState    inventory.State      `json:"readState"`
	Resources    []DiagnosticResource `json:"resources"`
	Tasks        []DiagnosticTask     `json:"tasks"`
	Partial      bool                 `json:"partial"`
}

func safeState(v string) string {
	switch v {
	case "fresh", "stale", "unavailable", "queued", "running", "succeeded", "failed", "pending", "completed", "skipped":
		return v
	}
	return "unknown"
}
func safeKind(v string) string {
	switch v {
	case "disk", "partition", "unallocated-range", "filesystem", "md", "pv", "vg", "thin-pool", "lv", "thin-volume":
		return v
	}
	return "unknown"
}
func decimal(v *string) *string {
	if v == nil || len(*v) > 32 {
		return nil
	}
	for _, r := range *v {
		if r < '0' || r > '9' {
			return nil
		}
	}
	if *v == "" {
		return nil
	}
	return v
}
func safeCapacity(c inventory.Capacity) inventory.Capacity {
	// Percent values already have typed bounds at collection; never copy source text.
	out := inventory.Capacity{BlockBytes: decimal(c.BlockBytes), FilesystemBytes: decimal(c.FilesystemBytes), UsedBytes: decimal(c.UsedBytes), AvailableBytes: decimal(c.AvailableBytes), VGFreeBytes: decimal(c.VGFreeBytes), Source: "storage-inventory"}
	for _, p := range []struct {
		in  *float64
		out **float64
	}{{c.DataUsedPercent, &out.DataUsedPercent}, {c.MetadataUsedPercent, &out.MetadataUsedPercent}} {
		if p.in != nil && *p.in >= 0 && *p.in <= 100 {
			*p.out = p.in
		}
	}
	if t, e := time.Parse(time.RFC3339Nano, c.SampledAt); e == nil {
		out.SampledAt = t.UTC().Format(time.RFC3339Nano)
	}
	return out
}
func (s *Service) Diagnostics(ctx context.Context, tasks TaskReader) (Diagnostic, error) {
	s.mu.Lock()
	d, _, stateErr := s.load()
	s.mu.Unlock()
	// Export must remain available while a storage task holds the write lease.
	// An uninitialised/unreadable metadata store uses a per-export salt instead.
	if d.Salt == "" {
		d.Salt = randomID()
	}
	o, e := s.source.Observe(ctx)
	out := Diagnostic{Version: 1, GeneratedAt: s.now(), Architecture: runtime.GOARCH, Runtime: runtime.Version(), Resources: []DiagnosticResource{}, Tasks: []DiagnosticTask{}, Partial: stateErr != nil || e != nil || o.Partial || o.Snapshot.ReadState != inventory.Fresh}
	out.OS = runtime.GOOS
	if raw, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil && len(raw) <= 256 && regexp.MustCompile(`^[A-Za-z0-9._+\-]+$`).MatchString(strings.TrimSpace(string(raw))) {
		out.Kernel = strings.TrimSpace(string(raw))
	} else {
		out.Partial = true
	}
	for _, source := range o.Snapshot.Sources {
		if source.ReadState != inventory.Fresh {
			out.Partial = true
		}
	}
	out.ReadState = inventory.State(safeState(string(o.Snapshot.ReadState)))
	ref := func(id string) string { return hash(d.Salt + "|" + id)[:24] }
	for i, r := range o.Snapshot.Resources {
		if r.ReadState != inventory.Fresh {
			out.Partial = true
		}
		if i >= 512 {
			out.Partial = true
			break
		}
		parents := []string{}
		for j, id := range r.Parents {
			if j >= 32 {
				out.Partial = true
				break
			}
			parents = append(parents, ref(id))
		}
		out.Resources = append(out.Resources, DiagnosticResource{ref(r.ID), safeKind(r.Kind), parents, inventory.State(safeState(string(r.ReadState))), r.ReadOnly, safeCapacity(r.Capacity)})
	}
	if tasks != nil {
		rows, e := tasks.List()
		if e != nil {
			out.Partial = true
		}
		for i, t := range rows {
			if i >= 128 {
				out.Partial = true
				break
			}
			stages := []string{}
			for j, step := range t.Steps {
				if j >= 32 {
					out.Partial = true
					break
				}
				stages = append(stages, safeState(step.State))
			}
			out.Tasks = append(out.Tasks, DiagnosticTask{ref(t.ID), safeState(t.State), stages})
		}
	}
	raw, e := json.Marshal(out)
	if e != nil || len(raw) > 512*1024 {
		return Diagnostic{}, errors.New("DIAGNOSTIC_LIMIT")
	}
	return out, nil
}
