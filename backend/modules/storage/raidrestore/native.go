package raidrestore

import (
	"context"
	"errors"
	"math"
	"os"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"github.com/istoreos/quickstart/backend/modules/storage/raidmetadata"
)

type Native struct {
	Reader         Reader
	ReadConfigured func(context.Context) ([]mdadmconfig.Array, error)
	SaveSelected   func(context.Context, mdadmconfig.Array) error
}

func (n Native) Configured(ctx context.Context) ([]mdadmconfig.Array, error) {
	if n.ReadConfigured == nil {
		return nil, errors.New("RAID_CONFIG_ADAPTER_MISSING")
	}
	return n.ReadConfigured(ctx)
}
func (n Native) Save(ctx context.Context, array mdadmconfig.Array) error {
	if !lease.Held(ctx) || n.SaveSelected == nil {
		return errors.New("RAID_CONFIG_ADAPTER_OR_LEASE_MISSING")
	}
	if e := n.verifyActive(ctx, array.UUID, array.Device); e != nil {
		return e
	}
	return n.SaveSelected(ctx, array)
}
func (n Native) geometry(ctx context.Context, snapshot inventory.Snapshot, r inventory.Resource, h *raidexec.Handles) (string, error) {
	if r.Kind == "disk" {
		if r.PartitionTable != "" {
			return "", errors.New("RAID_SELECTED_STRUCTURED_WHOLE_MEMBER_UNSUPPORTED")
		}
		return "", nil
	}
	if r.Kind != "partition" || len(r.Parents) != 1 || r.Extent == nil || r.Details["kernelRangeState"] != "fresh" {
		return "", errors.New("RAID_SELECTED_PARTITION_RANGE_UNKNOWN")
	}
	parent, ok := snapshot.Resource(r.Parents[0])
	if !ok || parent.Kind != "disk" || parent.PartitionTable != "gpt" {
		return "", errors.New("RAID_SELECTED_GPT_PARENT_REQUIRED")
	}
	fresh := false
	for _, source := range snapshot.Sources {
		if source.ID == "ranges:"+parent.ID && source.ReadState == inventory.Fresh {
			fresh = true
		}
	}
	if !fresh {
		return "", errors.New("RAID_SELECTED_RANGE_SOURCE_UNKNOWN")
	}
	table, e := h.ReadGPT(ctx, n.Reader, parent)
	if e != nil {
		return "", e
	}
	start, e1 := strconv.ParseUint(r.Extent.StartSector, 10, 64)
	length, e2 := strconv.ParseUint(r.Extent.LengthSectors, 10, 64)
	number, e3 := strconv.ParseUint(r.Details["partitionNumber"], 10, 32)
	sector, e4 := strconv.ParseUint(r.Extent.LogicalSectorBytes, 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || number == 0 || (sector != 512 && sector != 4096) || sector != table.Sector || sector != mustNumber(r.Details["logicalSectorBytes"]) || start > math.MaxUint64/(sector/512) || length > math.MaxUint64/(sector/512) || r.Details["kernelStart512"] != strconv.FormatUint(start*(sector/512), 10) || r.Details["kernelLength512"] != strconv.FormatUint(length*(sector/512), 10) {
		return "", errors.New("RAID_SELECTED_KERNEL_RANGE_CHANGED")
	}
	if e = table.CheckPartition(uint32(number), start, length, r.Identity.UUID); e != nil {
		return "", e
	}
	return table.Digest, nil
}
func mustNumber(raw string) uint64 { v, _ := strconv.ParseUint(raw, 10, 64); return v }
func (n Native) Member(ctx context.Context, snapshot inventory.Snapshot, r inventory.Resource) (Member, error) {
	h, e := raidexec.NewHandles()
	if e != nil {
		return Member{}, e
	}
	defer h.Close()
	raw, e := h.Inspect(ctx, n.Reader, r, false)
	if e != nil {
		return Member{}, e
	}
	m, e := raidmetadata.ParseMember(r, raw)
	if e != nil {
		return m, e
	}
	m.GPTDigest, e = n.geometry(ctx, snapshot, r, h)
	return m, e
}
func (n Native) verifyActive(ctx context.Context, uuid, device string) error {
	snapshot := n.Reader.Snapshot(ctx, true)
	for _, r := range snapshot.Resources {
		if r.Kind != "md" || r.CurrentPath != device {
			continue
		}
		actual, e := mdadmconfig.NormalizeUUID(r.Identity.UUID)
		if e != nil || actual != uuid || !r.Identity.Reliable || r.ReadState != inventory.Fresh {
			return errors.New("RAID_SELECTED_ACTIVE_UUID_CHANGED")
		}
		if r.Details["mdActivityState"] != "fresh" || r.Details["mdSyncAction"] != "idle" || (r.Details["mdDegraded"] != "0" && r.Details["mdSyncSupported"] != "false") {
			return errors.New("RAID_SELECTED_ACTIVE_NOT_VERIFIED")
		}
		return nil
	}
	return errors.New("RAID_SELECTED_ASSEMBLY_NOT_VERIFIED")
}
func (n Native) Assemble(ctx context.Context, group Group, device string) error {
	if !lease.Held(ctx) || !group.Eligible {
		return errors.New("RAID_SELECTED_APPROVAL_REQUIRED")
	}
	if _, e := mdadmconfig.NormalizeArray(mdadmconfig.Array{Device: device, UUID: group.UUID}); e != nil {
		return e
	}
	if group.ActiveDevice != "" {
		if group.ActiveDevice != device {
			return errors.New("RAID_SELECTED_ACTIVE_LOCATION_CHANGED")
		}
		return n.verifyActive(ctx, group.UUID, device)
	}
	if _, e := os.Lstat(device); !os.IsNotExist(e) {
		return errors.New("RAID_SELECTED_SLOT_OCCUPIED")
	}
	h, e := raidexec.NewHandles()
	if e != nil {
		return e
	}
	defer h.Close()
	snapshot := n.Reader.Snapshot(ctx, true)
	aliases := []string{}
	for _, member := range group.Members {
		pin, e := h.Pin(ctx, n.Reader, member.Resource, false)
		if e != nil {
			return e
		}
		aliases = append(aliases, pin.Alias())
		proof, e := n.geometry(ctx, snapshot, member.Resource, h)
		if e != nil || proof != member.GPTDigest {
			return errors.New("RAID_SELECTED_GPT_CHANGED")
		}
	}
	// Repeat raw member checks after the last source descriptor opens.
	current := Group{UUID: group.UUID, Members: []Member{}}
	snapshot = n.Reader.Snapshot(ctx, true)
	for _, member := range group.Members {
		r, ok := snapshot.Resource(member.Resource.ID)
		if !ok {
			return errors.New("RAID_SELECTED_MEMBER_MISSING")
		}
		raw, e := h.Inspect(ctx, n.Reader, r, false)
		if e != nil {
			return e
		}
		m, e := raidmetadata.ParseMember(r, raw)
		if e != nil {
			return e
		}
		m.GPTDigest, e = n.geometry(ctx, snapshot, r, h)
		if e != nil {
			return e
		}
		current.Members = append(current.Members, m)
	}
	raidmetadata.Qualify(&current)
	if !current.Eligible || groupDigest(current) != groupDigest(group) {
		return errors.New("RAID_SELECTED_FINAL_MEMBERS_CHANGED")
	}
	if _, e = os.Lstat(device); !os.IsNotExist(e) {
		return errors.New("RAID_SELECTED_SLOT_OCCUPIED")
	}
	if e = raidexec.ReserveMD(ctx, device); e != nil {
		return e
	}
	args := []string{"--assemble", "--readonly", "--uuid=" + group.UUID, device}
	args = append(args, aliases...)
	if _, e = h.Run(ctx, "仅组装选定UUID为只读阵列", "mdadm", args...); e != nil {
		return e
	}
	return n.verifyActive(ctx, group.UUID, device)
}

func (n Native) Facts(ctx context.Context, snapshot inventory.Snapshot, array inventory.Resource) (raidmetadata.ReplacementFacts, error) {
	facts, e := raidexec.KernelReplacementFacts(snapshot, array)
	if e != nil {
		return facts, e
	}
	var highest uint64
	known := false
	facts.RolesVerified = true
	for _, id := range array.Parents {
		r, ok := snapshot.Resource(id)
		if !ok {
			facts.RolesVerified = false
			continue
		}
		m, e := n.Member(ctx, snapshot, r)
		if e != nil || m.UUID != facts.UUID || m.Reason != "" {
			facts.RolesVerified = false
			continue
		}
		facts.Members = append(facts.Members, m)
		events, e := strconv.ParseUint(m.Events, 10, 64)
		if e == nil && (!known || events > highest) {
			known = true
			highest = events
		}
	}
	if known {
		facts.Events = strconv.FormatUint(highest, 10)
	}
	return facts, nil
}
