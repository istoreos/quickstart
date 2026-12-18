package dockerapp

import (
	"testing"
)

func TestColdCopyCapacityUsesRemainingChecksumTransferAndSafetyReserve(t *testing.T) {
	const mib = uint64(1024 * 1024)
	// A nonzero free directory is insufficient for the real planned transfer.
	if err := copySpace(20*mib, 30*mib, 30*mib); err == nil {
		t.Fatal("copy continued after target capacity dropped")
	}
	// A completed partial copy needs no second full allocation, but keeps the
	// same data-size-dependent reserve when its checksum comparison is clean.
	if err := copySpace(20*mib, 0, 30*mib); err != nil {
		t.Fatal(err)
	}
	if err := copySpace(18*mib, 0, 30*mib); err == nil {
		t.Fatal("recovery consumed safety reserve")
	}
	if err := copySpace(^uint64(0), ^uint64(0), 100); err == nil {
		t.Fatal("remaining size overflow admitted")
	}
}
func TestRsyncStatsCapacityIsBoundedAndUnknownIsNotZero(t *testing.T) {
	for _, raw := range []string{"", "Total transferred file size: unknown bytes\n", "Total transferred file size: -1 bytes\n", "Total transferred file size: 1 bytes\nTotal transferred file size: 2 bytes\n"} {
		if _, err := transferredBytes([]byte(raw)); err == nil {
			t.Fatal("unknown copy size became zero", raw)
		}
	}
	for raw, want := range map[string]uint64{"Total transferred file size: 0 bytes\n": 0, "Total transferred file size: 12,345 bytes\n": 12345} {
		got, err := transferredBytes([]byte(raw))
		if err != nil || got != want {
			t.Fatal(raw, got, err)
		}
	}
}
