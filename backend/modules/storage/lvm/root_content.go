package lvm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Private content primitive for the root owner. It never opens a path, mounts,
// merges, discards, formats or deletes a volume. The future offline owner must
// pin both devices, prove the snapshot read-only and root unmounted, and hold
// the canonical host lease before calling it. No HTTP/Session method exposes it.
const rootCopyChunk = 64 * 1024
const rootCopyCheckBytes = 4 * 1024 * 1024

type rootCopyTarget interface {
	io.ReaderAt
	io.WriterAt
	Sync() error
}

// RootCopyProgress contains counters only; it grants no device or copy access.
type RootCopyProgress struct {
	Bytes         uint64 `json:"bytes"`
	ChangedBytes  uint64 `json:"changedBytes"`
	WrittenBytes  uint64 `json:"writtenBytes"`
	VerifiedBytes uint64 `json:"verifiedBytes"`
	SourceSHA256  string `json:"sourceSHA256"`
}
type rootCopyStats = RootCopyProgress

type rootCopyHooks struct {
	// Admit must inspect fresh pool health/physical headroom for all remaining
	// changed chunks plus the owner's maintenance reserve. It also rechecks the
	// pinned source/target and external intent; unknown facts must stop writes.
	Admit func(context.Context, uint64) error
	// Phase persists outside the restored filesystem. "writing" MUST reach
	// durable storage before the first write. An error after it leaves the root
	// blocked, even if the bytes happened to finish. No automatic replay occurs.
	Phase func(string, rootCopyStats) error
}

func copyRootContent(ctx context.Context, source io.ReaderAt, target rootCopyTarget, size uint64, hooks rootCopyHooks) (stats rootCopyStats, result error) {
	if source == nil || target == nil || hooks.Admit == nil || hooks.Phase == nil || size == 0 || size > 1<<44 || size%rootCopyChunk != 0 {
		return stats, errors.New("ROOT_COPY_CONTEXT_INVALID")
	}
	stats.Bytes = size
	a, b := make([]byte, rootCopyChunk), make([]byte, rootCopyChunk)
	sourceHash, originHash := sha256.New(), sha256.New()
	read := func(reader io.ReaderAt, buf []byte, offset uint64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := reader.ReadAt(buf, int64(offset))
		if err != nil {
			return err
		}
		if n != len(buf) {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	for offset := uint64(0); offset < size; offset += rootCopyChunk {
		if err := read(source, a, offset); err != nil {
			return stats, err
		}
		if err := read(target, b, offset); err != nil {
			return stats, err
		}
		sourceHash.Write(a)
		originHash.Write(b)
		if !bytes.Equal(a, b) {
			stats.ChangedBytes += rootCopyChunk
		}
	}
	expectedSource, expectedOrigin := sourceHash.Sum(nil), originHash.Sum(nil)
	stats.SourceSHA256 = fmt.Sprintf("%x", expectedSource)
	if err := hooks.Phase("planned", stats); err != nil {
		return stats, err
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if err := hooks.Admit(ctx, stats.ChangedBytes); err != nil {
		return stats, err
	}
	if err := hooks.Phase("writing", stats); err != nil {
		return stats, err
	}
	// On error, sync any possibly partial write, but never claim completion or
	// change the saved writing intent. A short write can already modify bytes.
	synced := false
	attempted := false
	defer func() {
		if attempted && !synced {
			result = errors.Join(result, target.Sync())
		}
	}()
	sourceHash.Reset()
	originHash.Reset()
	nextCheck := uint64(rootCopyCheckBytes)
	nextCheckAt := time.Now().Add(time.Second)
	for offset := uint64(0); offset < size; offset += rootCopyChunk {
		if err := read(source, a, offset); err != nil {
			return stats, err
		}
		if err := read(target, b, offset); err != nil {
			return stats, err
		}
		sourceHash.Write(a)
		originHash.Write(b)
		if bytes.Equal(a, b) {
			continue
		}
		if stats.WrittenBytes+rootCopyChunk > stats.ChangedBytes {
			return stats, errors.New("ROOT_COPY_ORIGIN_CHANGED")
		}
		if stats.WrittenBytes >= nextCheck || time.Now().After(nextCheckAt) {
			if err := hooks.Admit(ctx, stats.ChangedBytes-stats.WrittenBytes); err != nil {
				return stats, err
			}
			nextCheck = stats.WrittenBytes + rootCopyCheckBytes
			nextCheckAt = time.Now().Add(time.Second)
		}
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		attempted = true
		n, err := target.WriteAt(a, int64(offset))
		if err != nil {
			return stats, err
		}
		if n != len(a) {
			return stats, io.ErrShortWrite
		}
		stats.WrittenBytes += rootCopyChunk
	}
	if !bytes.Equal(sourceHash.Sum(nil), expectedSource) || !bytes.Equal(originHash.Sum(nil), expectedOrigin) || stats.WrittenBytes != stats.ChangedBytes {
		return stats, errors.New("ROOT_COPY_INPUT_CHANGED")
	}
	if err := target.Sync(); err != nil {
		return stats, err
	}
	synced = true
	if err := hooks.Admit(ctx, 0); err != nil {
		return stats, err
	}
	sourceHash.Reset()
	for offset := uint64(0); offset < size; offset += rootCopyChunk {
		if err := read(source, a, offset); err != nil {
			return stats, err
		}
		if err := read(target, b, offset); err != nil {
			return stats, err
		}
		if !bytes.Equal(a, b) {
			return stats, errors.New("ROOT_COPY_READBACK_MISMATCH")
		}
		sourceHash.Write(a)
		stats.VerifiedBytes += rootCopyChunk
	}
	if !bytes.Equal(sourceHash.Sum(nil), expectedSource) {
		return stats, errors.New("ROOT_COPY_SOURCE_CHANGED")
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if err := hooks.Admit(ctx, 0); err != nil {
		return stats, err
	}
	if err := hooks.Phase("verified", stats); err != nil {
		return stats, err
	}
	return stats, nil
}

// Use exact physical thin counters, not filesystem free space or virtual LV
// limits. Extra reserve covers concurrent native users and mapping overhead;
// it is conservative admission, not a promise of reserved pool extents.
// RootWriteHeadroom checks physical COW headroom only and grants no root access.
func RootWriteHeadroom(pool inventory.Resource, remaining uint64) error {
	free, err := PoolAvailableBytes(pool)
	if err != nil {
		return err
	}
	chunk, err := number(pool.Details["chunk_size"])
	if err != nil || chunk != rootCopyChunk {
		return errors.New("ROOT_COPY_CHUNK_UNVERIFIED")
	}
	size, err := blockBytes(pool)
	if err != nil {
		return err
	}
	reserve := max(uint64(16*1024*1024), size/50)
	if free < reserve || remaining > free-reserve {
		return errors.New("ROOT_COPY_PHYSICAL_HEADROOM_LOW")
	}
	used, e1 := number(pool.Details["thinMetadataUsedBlocks"])
	total, e2 := number(pool.Details["thinMetadataTotalBlocks"])
	low, e3 := number(pool.Details["thinMetadataLowWatermark"])
	if e1 != nil || e2 != nil || e3 != nil || used > total || low > (total-used)/2 {
		return errors.New("ROOT_COPY_METADATA_HEADROOM_LOW")
	}
	return nil
}
