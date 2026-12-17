package inventory

// MDLayoutIssue is the shared read-only admission check for modifying the
// data layout above an assembled array. RAID member writes use a different
// path; a healthy array must never make its member partitions editable.
func MDLayoutIssue(r Resource) string {
	if r.Kind != "md" {
		return ""
	}
	if r.ReadState != Fresh || !r.Identity.Reliable || r.Identity.UUID == "" || r.Details["mdActivityState"] != "fresh" || r.Details["mdDegraded"] == "" || r.Details["mdArrayState"] == "" {
		return "MD_STATE_UNKNOWN"
	}
	if r.Details["mdDegraded"] != "0" {
		return "MD_DEGRADED"
	}
	if r.Details["mdSyncAction"] != "idle" {
		return "MD_BUSY"
	}
	switch r.Details["mdArrayState"] {
	case "active", "clean", "active-idle", "read-auto":
	default:
		return "MD_STATE_UNSAFE"
	}
	if r.ReadOnly || r.Protected {
		return "MD_PROTECTED"
	}
	return ""
}
