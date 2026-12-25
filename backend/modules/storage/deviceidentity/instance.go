// Package deviceidentity encodes a kernel disk instance. It grants no storage
// permission and never treats a device pathname as persistent identity.
package deviceidentity

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var bootID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type Instance struct {
	BootID, Sequence, Number, Bytes, Sector string
}

func decimal(value string, zero bool) bool {
	n, err := strconv.ParseUint(value, 10, 64)
	return err == nil && strconv.FormatUint(n, 10) == value && (zero || n != 0)
}

func (i Instance) Key() (string, error) {
	parts := strings.Split(i.Number, ":")
	if !bootID.MatchString(i.BootID) || !decimal(i.Sequence, false) || len(parts) != 2 || !decimal(parts[0], true) || !decimal(parts[1], true) || !decimal(i.Bytes, false) || i.Sector != "512" && i.Sector != "4096" {
		return "", fmt.Errorf("DEVICE_INSTANCE_UNKNOWN: 当前启动、内核设备实例或几何信息未核实")
	}
	bytes, _ := strconv.ParseUint(i.Bytes, 10, 64)
	sector, _ := strconv.ParseUint(i.Sector, 10, 64)
	if bytes%sector != 0 || i.Number == "0:0" {
		return "", fmt.Errorf("DEVICE_INSTANCE_GEOMETRY_INVALID")
	}
	return "boot:" + i.BootID + ":" + i.Sequence + ":" + i.Number, nil
}

// IsInstanceKey recognizes only the canonical key issued above. Geometry is
// intentionally not part of the key; every owning plan separately binds it.
func IsInstanceKey(key string) bool {
	p := strings.Split(key, ":")
	return len(p) == 5 && p[0] == "boot" && bootID.MatchString(p[1]) && decimal(p[2], false) && decimal(p[3], true) && decimal(p[4], true) && !(p[3] == "0" && p[4] == "0")
}
