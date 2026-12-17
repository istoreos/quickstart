package ownership

import "testing"

func TestFreezeProjectionRejectsUnknownAndRetainsAnyPendingPoint(t *testing.T) {
	raw := []byte(`{"version":1,"records":[{"volume":{"uuid":"volume-uuid"},"freezeState":"held"},{"volume":{"uuid":"volume-uuid"},"freezeState":"released"}]}`)
	states, e := FreezeProtection(raw)
	if e != nil || states["volume-uuid"] != "unconfirmed" {
		t.Fatal(states, e)
	}
	for _, raw := range []string{`null`, `{"version":2,"records":[]}`, `{"version":1,"records":[{"volume":{"uuid":"x"},"freezeState":"future"}]}`, `{"version":1,"records":[{"volume":{},"freezeState":"held"}]}`} {
		if _, e = FreezeProtection([]byte(raw)); e == nil {
			t.Fatal("bad protection treated as healthy", raw)
		}
	}
}
