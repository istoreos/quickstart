package raidexec

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidmetadata"
)

// KernelReplacementFacts avoids narrowing the original Add/Recover business
// to one superblock version or assuming all members share a data offset.
func KernelReplacementFacts(snapshot inventory.Snapshot, array inventory.Resource) (raidmetadata.ReplacementFacts, error) {
	return replacementFacts(snapshot, array, os.ReadFile)
}
func replacementFacts(snapshot inventory.Snapshot, array inventory.Resource, read func(string) ([]byte, error)) (raidmetadata.ReplacementFacts, error) {
	result := raidmetadata.ReplacementFacts{UUID: array.Identity.UUID, Level: array.Details["mdLevel"]}
	uuid, e := mdadmconfig.NormalizeUUID(array.Identity.UUID)
	if e != nil || array.Kind != "md" || array.Details["mdActivityState"] != "fresh" {
		return result, errors.New("RAID_REPLACEMENT_ARRAY_UNKNOWN")
	}
	result.UUID = uuid
	component, e := strconv.ParseUint(array.Details["mdComponentKiB"], 10, 64)
	if e != nil || component == 0 || component > ^uint64(0)/2 {
		return result, errors.New("RAID_REPLACEMENT_COMPONENT_UNKNOWN")
	}
	result.Component512 = strconv.FormatUint(component*2, 10)
	result.Devices, _ = strconv.Atoi(array.Details["mdRaidDevices"])
	var largest uint64
	found := false
	for _, id := range array.Parents {
		r, ok := snapshot.Resource(id)
		if !ok || r.ReadState != inventory.Fresh || !r.Identity.Reliable || r.Details["kernelName"] == "" {
			return result, errors.New("RAID_REPLACEMENT_MEMBER_UNKNOWN")
		}
		if !found {
			result.LogicalSectorBytes = r.Details["logicalSectorBytes"]
			found = true
		} else if r.Details["logicalSectorBytes"] != result.LogicalSectorBytes {
			return result, errors.New("RAID_REPLACEMENT_SECTOR_CONFLICT")
		}
		raw, e := read(filepath.Join("/sys/dev/block", array.Details["majorMinor"], "md", "dev-"+r.Details["kernelName"], "offset"))
		if e != nil {
			return result, e
		}
		offset, e := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
		if e != nil {
			return result, e
		}
		if offset > largest {
			largest = offset
		}
	}
	if !found {
		return result, errors.New("RAID_REPLACEMENT_MEMBER_UNKNOWN")
	}
	result.DataOffset512 = strconv.FormatUint(largest, 10)
	return result, nil
}
