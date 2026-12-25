package ownership

import "testing"

func TestRegisteredSourceReobservationKeepsHardwareAndGeometryBound(t *testing.T) {
	old := Source{Key: "boot:f3429b87-f81b-4f98-92fa-38b52981b6de:11:8:32", Bytes: "1073741824", Sector: "512"}
	now := old
	now.Key = "boot:f3429b87-f81b-4f98-92fa-38b52981b6df:4:8:16"
	if !MatchesRegisteredSource(old, now) {
		t.Fatal("fully registered native PV cannot be reobserved after boot")
	}
	for _, mutate := range []func(*Source){
		func(s *Source) { s.Key = "serial:other" },
		func(s *Source) { s.Key = "boot:not-a-proof" },
		func(s *Source) { s.Bytes = "2147483648" },
		func(s *Source) { s.Sector = "4096" },
	} {
		changed := now
		mutate(&changed)
		if MatchesRegisteredSource(old, changed) {
			t.Fatal("reobservation discarded provenance/geometry", changed)
		}
	}
	a, b := old, now
	a.ParentKey, b.ParentKey = a.Key, b.Key
	a.Key, b.Key = "disk:old:f3429b87-f81b-4f98-92fa-38b52981b6de", "disk:new:f3429b87-f81b-4f98-92fa-38b52981b6de"
	a.Start, b.Start, a.Length, b.Length = "8192", "8192", "2097152", "2097152"
	if !MatchesRegisteredSource(a, b) {
		t.Fatal("same registered partition UUID/range cannot be reobserved")
	}
	b.Start = "16384"
	if MatchesRegisteredSource(a, b) {
		t.Fatal("different partition range accepted")
	}
	a, b = old, now
	a.Key, b.Key = "serial:one", "serial:other"
	if MatchesRegisteredSource(a, b) {
		t.Fatal("hardware mismatch fell back to instance semantics")
	}
}
