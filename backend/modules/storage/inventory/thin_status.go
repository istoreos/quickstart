package inventory

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// LVM --readonly intentionally omits live usage. Query the kernel without a
// flush, activation or metadata write, and bind its name to the sysfs DM UUID.
// Kernel format: docs.kernel.org/admin-guide/device-mapper/thin-provisioning.html.
func parseThinStatus(line string) (map[string]string, error) {
	f := strings.Fields(line)
	if len(f) != 13 || !strings.HasSuffix(f[0], ":") || f[1] != "0" || f[3] != "thin-pool" {
		return nil, errors.New("THIN_STATUS_INVALID")
	}
	d := map[string]string{}
	for _, spec := range []struct {
		index       int
		used, total string
	}{{5, "thinMetadataUsedBlocks", "thinMetadataTotalBlocks"}, {6, "thinDataUsedBlocks", "thinDataTotalBlocks"}} {
		u, t, ok := strings.Cut(f[spec.index], "/")
		used, e1 := strconv.ParseUint(u, 10, 64)
		total, e2 := strconv.ParseUint(t, 10, 64)
		if !ok || e1 != nil || e2 != nil || total == 0 || used > total {
			return nil, errors.New("THIN_STATUS_CAPACITY_INVALID")
		}
		d[spec.used], d[spec.total] = strconv.FormatUint(used, 10), strconv.FormatUint(total, 10)
	}
	for _, index := range []int{2, 4, 12} {
		if _, err := strconv.ParseUint(f[index], 10, 64); err != nil {
			return nil, errors.New("THIN_STATUS_INTEGER_INVALID")
		}
	}
	if f[8] != "rw" && f[8] != "ro" && f[8] != "out_of_data_space" {
		return nil, errors.New("THIN_STATUS_MODE_UNKNOWN")
	}
	if f[9] != "discard_passdown" && f[9] != "no_discard_passdown" && f[9] != "ignore_discard" {
		return nil, errors.New("THIN_STATUS_DISCARD_UNKNOWN")
	}
	if f[10] != "error_if_no_space" && f[10] != "queue_if_no_space" {
		return nil, errors.New("THIN_STATUS_FULL_POLICY_UNKNOWN")
	}
	if f[11] != "-" && f[11] != "needs_check" {
		return nil, errors.New("THIN_STATUS_CHECK_UNKNOWN")
	}
	d["thinMode"], d["thinDiscard"], d["thinFullPolicy"], d["thinNeedsCheck"], d["thinMetadataLowWatermark"] = f[8], f[9], f[10], f[11], f[12]
	d["thinKernelSectors512"] = f[2]
	return d, nil
}

func (c *Collector) thinStatus(ctx context.Context, s *Snapshot) {
	hasPool := false
	for _, r := range s.Resources {
		if r.Kind == "thin-pool" {
			hasPool = true
			break
		}
	}
	if !hasPool {
		return
	}
	raw, err := c.host.Output(ctx, "dmsetup", "status", "--target", "thin-pool", "--noflush")
	lines := map[string][]string{}
	if err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			name, _, ok := strings.Cut(line, ":")
			if ok {
				lines[name] = append(lines[name], line)
			}
		}
	}
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind != "thin-pool" {
			continue
		}
		r.Details = ensure(r.Details)
		r.Details["thinStatusState"] = "unknown"
		readErr := err
		expected := "LVM-" + strings.ReplaceAll(r.Details["vgUUID"], "-", "") + strings.ReplaceAll(r.Identity.UUID, "-", "") + "-tpool"
		if readErr == nil && (r.Details["dmUUID"] != expected || len(lines[r.Details["dmName"]]) != 1) {
			readErr = errors.New("THIN_KERNEL_IDENTITY_UNKNOWN")
		}
		var facts map[string]string
		if readErr == nil {
			facts, readErr = parseThinStatus(lines[r.Details["dmName"]][0])
		}
		if readErr == nil {
			for key, value := range facts {
				r.Details[key] = value
			}
			r.Details["thinStatusState"], r.Details["thinStatusSampledAt"] = "fresh", s.SampledAt
			r.Details["thinStatusSource"] = "dmsetup-status--noflush"
			r.Capacity.Source = "lvs+dmsetup"
			for _, pair := range []struct {
				used, total string
				destination **float64
			}{{"thinDataUsedBlocks", "thinDataTotalBlocks", &r.Capacity.DataUsedPercent}, {"thinMetadataUsedBlocks", "thinMetadataTotalBlocks", &r.Capacity.MetadataUsedPercent}} {
				u, _ := strconv.ParseUint(facts[pair.used], 10, 64)
				t, _ := strconv.ParseUint(facts[pair.total], 10, 64)
				value := float64(u) / float64(t) * 100
				*pair.destination = &value
			}
		} else {
			r.Details["thinStatusError"] = fmt.Sprint(readErr)
			// A historical value stays explicitly stale; an initial failure stays
			// unknown. It must never become a ready zero-capacity measurement.
			if c.last != nil {
				if old, ok := c.last.Resource(r.ID); ok && old.Details["thinStatusSampledAt"] != "" {
					r.Capacity.DataUsedPercent, r.Capacity.MetadataUsedPercent = old.Capacity.DataUsedPercent, old.Capacity.MetadataUsedPercent
					r.Capacity.Source = old.Capacity.Source
					for key, value := range old.Details {
						if strings.HasPrefix(key, "thin") && key != "thinStatusState" && key != "thinStatusError" {
							r.Details[key] = value
						}
					}
					r.Details["thinStatusState"] = "stale"
				}
			}
		}
		c.source(s, "thin-status:"+r.ID, readErr)
	}
}
