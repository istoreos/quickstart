package inventory

import (
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/deviceidentity"
)

// Hardware identity remains preferred. Only native disk observations can use
// the boot-scoped fallback; registered image disks keep their original owner.
func (c *Collector) diskInstance(d map[string]any, identity Identity) Identity {
	if text(d["type"]) != "disk" || identity.Reason == "DUPLICATE_IDENTITY" {
		return identity
	}
	name := text(d["kname"])
	if name == "" || strings.ContainsAny(name, "/\\\x00") {
		return identity
	}
	physical := c.host.Resolve("/sys/class/block/" + name)
	if !strings.HasPrefix(physical, "/sys/devices/") || strings.Contains(physical, "/virtual/") {
		return identity
	}
	boot, bootErr := c.host.ReadFile("/proc/sys/kernel/random/boot_id")
	sequence, seqErr := c.host.ReadFile("/sys/class/block/" + name + "/diskseq")
	if bootErr != nil || seqErr != nil {
		return identity
	}
	i := deviceidentity.Instance{BootID: strings.TrimSpace(string(boot)), Sequence: strings.TrimSpace(string(sequence)), Number: text(d["maj:min"]), Bytes: strconv.FormatUint(number(d["size"]), 10), Sector: strconv.FormatUint(number(d["log-sec"]), 10)}
	key, err := i.Key()
	if err != nil {
		return identity
	}
	identity.BootID, identity.DiskSequence = i.BootID, i.Sequence
	if identity.WWN == "" && identity.Serial == "" && !identity.Reliable {
		identity.Key, identity.Scope, identity.Reliable, identity.Reason = key, "boot", true, ""
	}
	return identity
}
