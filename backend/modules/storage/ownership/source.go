package ownership

import (
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/deviceidentity"
)

var partitionUUID = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

// MatchesRegisteredSource compares geometry after the caller has proved the
// original, unique PV/VG/pool UUIDs and owner tags. It is never write admission
// or a way to validate an old plan. No registry or task is rewritten here.
func MatchesRegisteredSource(expected, current Source) bool {
	if expected == current {
		return true
	}
	if expected.Bytes != current.Bytes || expected.Sector != current.Sector || expected.Start != current.Start || expected.Length != current.Length {
		return false
	}
	if expected.ParentKey == "" && current.ParentKey == "" {
		return deviceidentity.IsInstanceKey(expected.Key) && deviceidentity.IsInstanceKey(current.Key)
	}
	if !deviceidentity.IsInstanceKey(expected.ParentKey) || !deviceidentity.IsInstanceKey(current.ParentKey) {
		return false
	}
	// Partitions retain their GPT UUID while the boot-scoped parent ID changes.
	old := expected.Key[strings.LastIndex(expected.Key, ":")+1:]
	now := current.Key[strings.LastIndex(current.Key, ":")+1:]
	return partitionUUID.MatchString(old) && strings.EqualFold(old, now)
}
