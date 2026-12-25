package ext4

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

// EditorRangeClear is limited to a signed future partition that is currently
// free in the exact GPT. It never opens an invented partition path.
type EditorRangeClear struct {
	Disk      inventory.Resource
	Bounds    Bounds
	GPTDigest string
	Expected  *EditorResidual
}

func (System) ClearEditorRange(ctx context.Context, intent EditorRangeClear) error {
	if ctx.Value(editorExecutionKey{}) != true {
		return errors.New("EDITOR_RANGE_CLEAR_SCOPE_INVALID")
	}
	return clearVerifiedRange(ctx, intent)
}

// LayoutRangeClear is used by the older ordinary and purpose layout plans.
// OldUUIDs come from the signed plan; a signature discovered at execution is
// accepted only when its UUID was already part of that plan.
type LayoutRangeClear struct {
	Disk      inventory.Resource
	Bounds    Bounds
	GPTDigest string
	OldUUIDs  []string
	Action    string
}

func (System) ClearLayoutRange(ctx context.Context, intent LayoutRangeClear) error {
	if intent.Action != "ordinary-layout" && intent.Action != "purpose-layout" {
		return errors.New("LAYOUT_RANGE_CLEAR_SCOPE_INVALID")
	}
	residuals, err := (System{}).EditorResiduals(ctx, intent.Disk, []Bounds{intent.Bounds})
	if err != nil {
		return err
	}
	var expected *EditorResidual
	if len(residuals) > 1 {
		return errors.New("LAYOUT_RANGE_CLEAR_SIGNATURE_AMBIGUOUS")
	}
	if len(residuals) == 1 {
		residual := residuals[0]
		if !dataFilesystemUUID(residual.Filesystem, residual.UUID) {
			return errors.New("LAYOUT_RANGE_CLEAR_SIGNATURE_UNSUPPORTED")
		}
		approved := false
		for _, uuid := range intent.OldUUIDs {
			approved = approved || strings.EqualFold(uuid, residual.UUID)
		}
		if !approved {
			return errors.New("LAYOUT_RANGE_CLEAR_SIGNATURE_UNAPPROVED")
		}
		expected = &residual
	}
	return clearVerifiedRange(ctx, EditorRangeClear{Disk: intent.Disk, Bounds: intent.Bounds, GPTDigest: intent.GPTDigest, Expected: expected})
}

func clearVerifiedRange(ctx context.Context, intent EditorRangeClear) error {
	if (intent.Disk.Kind != "disk" && intent.Disk.Kind != "md") || inventory.MDLayoutIssue(intent.Disk) != "" || !intent.Disk.Identity.Reliable || intent.Disk.Identity.Key == "" || intent.GPTDigest == "" {
		return errors.New("EDITOR_RANGE_CLEAR_SCOPE_INVALID")
	}
	size, sector, err := geometry(intent.Disk)
	if err != nil || intent.Bounds.End < intent.Bounds.Start || intent.Bounds.End >= size/sector {
		return errors.New("EDITOR_RANGE_CLEAR_BOUNDS_INVALID")
	}
	if intent.Expected != nil && (intent.Expected.Bounds != intent.Bounds || intent.Expected.UUID == "" || !dataFilesystemUUID(intent.Expected.Filesystem, intent.Expected.UUID)) {
		return errors.New("EDITOR_RANGE_CLEAR_PROOF_INVALID")
	}
	return lease.Run(ctx, "在新分区可见前清理已确认范围", func() error {
		release, err := blockprobe.Idle(ctx)
		if err != nil {
			return err
		}
		defer release()
		fd, err := unix.Open(intent.Disk.CurrentPath, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		file := os.NewFile(uintptr(fd), intent.Disk.CurrentPath)
		defer file.Close()
		if err = checkMBRDescriptor(fd, intent.Disk, size, sector); err != nil {
			return err
		}
		table, err := readGPT(file, sector, size)
		if err != nil || table.Digest != intent.GPTDigest || intent.Bounds.Start < table.First || intent.Bounds.End > table.Last {
			return errors.New("EDITOR_RANGE_CLEAR_GPT_CHANGED")
		}
		parts, err := table.Partitions()
		if err != nil {
			return err
		}
		for _, part := range parts {
			if overlaps(part.Bounds, intent.Bounds) {
				return errors.New("EDITOR_RANGE_CLEAR_PARTITION_OVERLAP")
			}
		}
		offset := intent.Bounds.Start * sector
		length := (intent.Bounds.End - intent.Bounds.Start + 1) * sector
		fields, found, err := probeFilesystemRange(ctx, file, offset, length)
		if err != nil {
			return err
		}
		if found != (intent.Expected != nil) || found && (fields["TYPE"] != intent.Expected.Filesystem || !strings.EqualFold(fields["UUID"], intent.Expected.UUID)) {
			return errors.New("EDITOR_RANGE_CLEAR_SIGNATURE_CHANGED")
		}
		zero := make([]byte, 1024*1024)
		for at, end := uint64(0), min(length, uint64(16*1024*1024)); at < end; at += uint64(len(zero)) {
			if err = ctx.Err(); err != nil {
				return err
			}
			chunk := zero[:min(uint64(len(zero)), end-at)]
			if n, e := file.WriteAt(chunk, int64(offset+at)); e != nil || n != len(chunk) {
				if e != nil {
					return e
				}
				return io.ErrShortWrite
			}
		}
		// Btrfs also has superblock mirrors beyond the initial 16 MiB.
		for _, at := range []uint64{64*1024*1024 + 0x40, 256*1024*1024*1024 + 0x40} {
			if at+8 > length {
				continue
			}
			var magic [8]byte
			if _, err = file.ReadAt(magic[:], int64(offset+at)); err != nil {
				return err
			}
			if string(magic[:]) == "_BHRfS_M" {
				if _, err = file.WriteAt(zero[:8], int64(offset+at)); err != nil {
					return err
				}
			}
		}
		if err = file.Sync(); err != nil {
			return err
		}
		if _, found, err = probeFilesystemRange(ctx, file, offset, length); err != nil || found {
			return errors.New("EDITOR_RANGE_CLEAR_VERIFY_FAILED")
		}
		return nil
	})
}

func (w *editorRun) expectedRangeSignature(op EditorOperation) *EditorResidual {
	if op.Residual != nil {
		return op.Residual
	}
	for _, old := range w.p.Operations {
		if old.Kind == "delete" && old.Original != nil && old.Bounds.Start == op.Bounds.Start && contains(op.DependsOn, old.ID) && len(old.OldUUIDs) == 1 {
			return &EditorResidual{Bounds: op.Bounds, Filesystem: old.Original.Filesystem, UUID: old.OldUUIDs[0]}
		}
	}
	if w.p.BeforeMBR != nil {
		for _, old := range w.p.BeforeMBR.Partitions {
			if old.Bounds.Start == op.Bounds.Start {
				return &EditorResidual{Bounds: op.Bounds, Filesystem: old.Filesystem, UUID: old.UUID}
			}
		}
	}
	return nil
}
