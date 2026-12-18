package maintenance

import (
	"testing"
	"time"
)

func TestSlowBusyDiskAndFastIOBothDefer(t *testing.T) {
	for _, sample := range []ioSample{{Sectors: 100, BusyMS: 200, WeightedMS: 200}, {Sectors: 100000, BusyMS: 1, WeightedMS: 1}, {Sectors: 100, BusyMS: 1, WeightedMS: 200}} {
		if e := ioConflict(ioSample{}, sample, 250*time.Millisecond); e == nil {
			t.Fatal("heavy IO accepted", sample)
		}
	}
	if e := ioConflict(ioSample{}, ioSample{Sectors: 10, BusyMS: 1, WeightedMS: 1}, 250*time.Millisecond); e != nil {
		t.Fatal(e)
	}
	if _, e := parseIO([]byte("unknown")); e == nil {
		t.Fatal("unknown stat accepted")
	}
	if e := ioConflict(ioSample{BusyMS: 5}, ioSample{BusyMS: 1}, time.Second); e == nil {
		t.Fatal("counter reset accepted")
	}
}
