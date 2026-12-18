package raidexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

// Inspect is strictly read-only even for protected/readonly members. A held
// descriptor, not the public device pathname, is passed to mdadm --examine.
func (h *Handles) Inspect(ctx context.Context, reader approved.Reader, r inventory.Resource, export bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	pin, e := h.pinReference(ctx, reader, r)
	if e != nil {
		return "", e
	}
	args := []string{"--examine"}
	if export {
		args = append(args, "--export")
	}
	cmd := exec.CommandContext(ctx, "mdadm")
	lease.Attach(ctx, cmd)
	args = append(args, "/proc/self/fd/"+strconv.Itoa(3+len(cmd.ExtraFiles)))
	cmd.Args = append(cmd.Args, args...)
	cmd.ExtraFiles = append(cmd.ExtraFiles, pin.file)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out := &boundedOutput{}
	cmd.Stdout = out
	cmd.Stderr = out
	e = cmd.Run()
	return out.String(), e
}

// ReadGPT shares the held-descriptor parser without exposing a raw FD or
// requiring a writable alias. Discovery can retain readonly/protected facts.
func (h *Handles) ReadGPT(ctx context.Context, reader approved.Reader, r inventory.Resource) (ext4.GPT, error) {
	if r.Kind != "disk" || r.PartitionTable != "gpt" || r.Capacity.BlockBytes == nil {
		return ext4.GPT{}, errors.New("RAID_GPT_SOURCE_UNKNOWN")
	}
	pin, e := h.pinReference(ctx, reader, r)
	if e != nil {
		return ext4.GPT{}, e
	}
	sector, e1 := strconv.ParseUint(r.Details["logicalSectorBytes"], 10, 64)
	size, e2 := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
	if e1 != nil || e2 != nil {
		return ext4.GPT{}, errors.New("RAID_GPT_GEOMETRY_UNKNOWN")
	}
	return ext4.ReadGPTFrom(pin.file, sector, size)
}
