package lvm

import (
	"bytes"
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"io"
	"reflect"
	"strconv"
	"testing"
)

type copyMemory struct {
	data          []byte
	writes, syncs int
	write         func([]byte, int64) (int, error)
	syncErr       error
}

func (m *copyMemory) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(m.data)) {
		return 0, io.EOF
	}
	n := copy(p, m.data[off:])
	if n != len(p) {
		return n, io.EOF
	}
	return n, nil
}
func (m *copyMemory) WriteAt(p []byte, off int64) (int, error) {
	m.writes++
	if m.write != nil {
		return m.write(p, off)
	}
	return copy(m.data[off:], p), nil
}
func (m *copyMemory) Sync() error { m.syncs++; return m.syncErr }
func copyFixture() ([]byte, *copyMemory) {
	src := bytes.Repeat([]byte{7}, 3*rootCopyChunk)
	dst := append([]byte(nil), src...)
	clear(dst[:rootCopyChunk])
	clear(dst[2*rootCopyChunk:])
	return src, &copyMemory{data: dst}
}
func copyHooks(phases *[]string) rootCopyHooks {
	return rootCopyHooks{Admit: func(context.Context, uint64) error { return nil }, Phase: func(p string, _ rootCopyStats) error { *phases = append(*phases, p); return nil }}
}
func TestRootCopyPreservesSourceAndWritesOnlyDifferentChunks(t *testing.T) {
	src, dst := copyFixture()
	original := append([]byte(nil), src...)
	phases := []string{}
	h := copyHooks(&phases)
	h.Phase = func(p string, s rootCopyStats) error {
		phases = append(phases, p)
		if p == "writing" && dst.writes != 0 {
			t.Fatal("write preceded durable intent")
		}
		if p == "verified" && (dst.syncs != 1 || s.VerifiedBytes != uint64(len(src))) {
			t.Fatal("completion without sync/readback")
		}
		return nil
	}
	s, err := copyRootContent(context.Background(), bytes.NewReader(src), dst, uint64(len(src)), h)
	if err != nil || dst.writes != 2 || s.WrittenBytes != 2*rootCopyChunk || !bytes.Equal(dst.data, src) || !bytes.Equal(src, original) || !reflect.DeepEqual(phases, []string{"planned", "writing", "verified"}) {
		t.Fatalf("stats=%+v phases=%v err=%v", s, phases, err)
	}
}
func TestRootCopyRefusesBeforeAnyWrite(t *testing.T) {
	for _, stage := range []string{"context", "source-read", "target-read", "planned", "capacity", "writing", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			src, dst := copyFixture()
			phases := []string{}
			h := copyHooks(&phases)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var source io.ReaderAt = bytes.NewReader(src)
			switch stage {
			case "context":
				h.Phase = nil
			case "source-read":
				source = bytes.NewReader(src[:1])
			case "target-read":
				dst.data = dst.data[:1]
			case "planned", "writing":
				h.Phase = func(p string, _ rootCopyStats) error {
					if p == stage {
						return errors.New("persist denied")
					}
					return nil
				}
			case "capacity":
				h.Admit = func(context.Context, uint64) error { return errors.New("pool unknown") }
			case "cancel":
				cancel()
			}
			_, err := copyRootContent(ctx, source, dst, uint64(len(src)), h)
			if err == nil || dst.writes != 0 {
				t.Fatalf("writes=%d err=%v", dst.writes, err)
			}
		})
	}
}
func TestRootCopyFailureNeverMarksVerified(t *testing.T) {
	for _, failure := range []string{"short-write", "io-error", "sync", "corrupt-write", "cancel-after-write", "source-change", "origin-change", "verified-persist"} {
		t.Run(failure, func(t *testing.T) {
			src, dst := copyFixture()
			phases := []string{}
			h := copyHooks(&phases)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch failure {
			case "short-write":
				dst.write = func(p []byte, o int64) (int, error) { copy(dst.data[o:], p[:len(p)/2]); return len(p) / 2, nil }
			case "io-error":
				dst.write = func(p []byte, o int64) (int, error) { copy(dst.data[o:], p[:32]); return 32, errors.New("device I/O") }
			case "sync":
				dst.syncErr = errors.New("flush failed")
			case "corrupt-write":
				dst.write = func(p []byte, o int64) (int, error) { copy(dst.data[o:], p); dst.data[o]++; return len(p), nil }
			case "cancel-after-write":
				dst.write = func(p []byte, o int64) (int, error) { copy(dst.data[o:], p); cancel(); return len(p), nil }
			case "source-change", "origin-change":
				h.Phase = func(p string, _ rootCopyStats) error {
					phases = append(phases, p)
					if p == "writing" {
						if failure == "source-change" {
							src[0]++
						} else {
							dst.data[rootCopyChunk]++
						}
					}
					return nil
				}
			case "verified-persist":
				h.Phase = func(p string, _ rootCopyStats) error {
					if p == "verified" {
						return errors.New("persist failed")
					}
					phases = append(phases, p)
					return nil
				}
			}
			_, err := copyRootContent(ctx, bytes.NewReader(src), dst, uint64(len(src)), h)
			if err == nil {
				t.Fatal("accepted failure")
			}
			for _, p := range phases {
				if p == "verified" {
					t.Fatal("marked verified on error")
				}
			}
			if dst.writes > 0 && dst.syncs == 0 {
				t.Fatal("partial write not flushed")
			}
		})
	}
}
func TestRootCopyChecksRemainingPhysicalBudget(t *testing.T) {
	size := uint64(2 * rootCopyCheckBytes)
	src := bytes.Repeat([]byte{1}, int(size))
	dst := &copyMemory{data: make([]byte, size)}
	phases := []string{}
	h := copyHooks(&phases)
	budgets := []uint64{}
	h.Admit = func(_ context.Context, left uint64) error {
		budgets = append(budgets, left)
		if len(budgets) > 1 {
			return errors.New("pool headroom lost")
		}
		return nil
	}
	s, err := copyRootContent(context.Background(), bytes.NewReader(src), dst, size, h)
	if err == nil || s.WrittenBytes != rootCopyCheckBytes || !reflect.DeepEqual(budgets, []uint64{size, size - rootCopyCheckBytes}) {
		t.Fatalf("stats=%+v budgets=%v err=%v", s, budgets, err)
	}
}

func TestRootCopyRequiresPhysicalAndMetadataHeadroom(t *testing.T) {
	// capacityFixture is intentionally avoided: use the exact monitor contract.
	pool := inventory.Resource{ReadState: inventory.Fresh, Capacity: inventory.Capacity{BlockBytes: ptrCopyBytes(64 * 1024 * 1024)}, Details: map[string]string{"thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "error_if_no_space", "discards": "nopassdown", "thinDiscard": "no_discard_passdown", "thinDataUsedBlocks": "100", "thinDataTotalBlocks": "1024", "chunk_size": "65536", "thinMetadataUsedBlocks": "32", "thinMetadataTotalBlocks": "4096", "lv_metadata_size": "16777216", "thinMetadataLowWatermark": "1024"}}
	if err := RootWriteHeadroom(pool, 16*1024*1024); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"space", "metadata", "chunk", "stale", "unhealthy"} {
		t.Run(bad, func(t *testing.T) {
			p := pool
			p.Details = map[string]string{}
			for k, v := range pool.Details {
				p.Details[k] = v
			}
			switch bad {
			case "space":
				p.Details["thinDataUsedBlocks"] = "900"
			case "metadata":
				p.Details["thinMetadataUsedBlocks"] = "2200"
			case "chunk":
				p.Details["chunk_size"] = "131072"
			case "stale":
				p.ReadState = inventory.Stale
			case "unhealthy":
				p.Details["thinMode"] = "ro"
			}
			if RootWriteHeadroom(p, 16*1024*1024) == nil {
				t.Fatal("unsafe pool admitted")
			}
		})
	}
}
func ptrCopyBytes(v uint64) *string { s := strconv.FormatUint(v, 10); return &s }
