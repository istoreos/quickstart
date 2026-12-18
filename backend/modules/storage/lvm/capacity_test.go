package lvm

import (
	"math"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestCapacityReservesMetadataSpareAndPhysicalMaintenanceSpace(t *testing.T) {
	p, err := policy(1024*1024*1024, 1323008)
	if err != nil {
		t.Fatal(err)
	}
	if p.MetadataBytes != 16*1024*1024 || p.SpareBytes != p.MetadataBytes || p.DataBytes+p.MetadataBytes+p.SpareBytes+p.VGReserveBytes != p.VGBytes || p.DataBytes%p.ExtentBytes != 0 || p.VGReserveBytes < 2*p.MetadataBytes {
		t.Fatal(p)
	}
	for _, spec := range [][2]uint64{{128 * 1024 * 1024, 1323008}, {1024 * 1024 * 1024, 0}, {math.MaxUint64, 1}, {1 << 40, math.MaxUint64}} {
		if _, err := policy(spec[0], spec[1]); err == nil {
			t.Fatal("accepted", spec)
		}
	}
}
func healthyPool() inventory.Resource {
	return inventory.Resource{ReadState: inventory.Fresh, Capacity: inventory.Capacity{BlockBytes: str(536870912)}, Details: map[string]string{"discards": "passdown", "thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "error_if_no_space", "thinDataUsedBlocks": "0", "thinDataTotalBlocks": "8192", "thinMetadataUsedBlocks": "418", "thinMetadataTotalBlocks": "4096", "thinMetadataLowWatermark": "1024", "chunk_size": "65536", "lv_metadata_size": "16777216"}}
}

func TestApplicationCopyBudgetUsesPhysicalPoolSpaceAndRejectsUnknown(t *testing.T) {
	p := healthyPool()
	p.Details["thinDataUsedBlocks"] = "1"
	got, err := PoolAvailableBytes(p)
	if err != nil || got != 536870912-65536 {
		t.Fatal(got, err)
	}
	p.Details["thinDataUsedBlocks"] = ""
	if _, err = PoolAvailableBytes(p); err == nil {
		t.Fatal("unknown data usage became physical free space")
	}
}
func TestAllocationStopsForUnknownFullMetadataPressureOrInconsistentReports(t *testing.T) {
	if err := checkPoolPressure(healthyPool()); err != nil {
		t.Fatal(err)
	}
	for _, spec := range [][2]string{{"discards", "ignore"}, {"discards", ""}, {"thinStatusState", "stale"}, {"thinMode", "out_of_data_space"}, {"thinNeedsCheck", "needs_check"}, {"thinFullPolicy", "queue_if_no_space"}, {"thinDataUsedBlocks", "8192"}, {"thinMetadataUsedBlocks", "3072"}, {"thinMetadataUsedBlocks", "4096"}, {"thinMetadataLowWatermark", ""}, {"thinDataTotalBlocks", "16384"}, {"lv_metadata_size", "33554432"}, {"chunk_size", "18446744073709551615"}} {
		r := healthyPool()
		r.Details[spec[0]] = spec[1]
		if err := checkPoolPressure(r); err == nil {
			t.Fatal("accepted", spec)
		}
	}
}

func TestNoPassdownStillReclaimsPoolMappings(t *testing.T) {
	r := healthyPool()
	r.Details["discards"] = "nopassdown"
	r.Details["thinDiscard"] = "no_discard_passdown"
	if err := checkPoolPressure(r); err != nil {
		t.Fatal(err)
	}
}
