package execution

import (
	"context"
	"testing"
)

func TestBothIdentityModesInvalidateOldPlansBeforeAnyWrite(t *testing.T) {
	for _, mode := range []string{"hardware", "boot"} {
		for _, change := range []string{"boot", "disk-instance", "geometry"} {
			t.Run(mode+"/"+change, func(t *testing.T) {
				r, request := fixture()
				i := &r.s.Resources[0].Identity
				i.BootID, i.DiskSequence = "f3429b87-f81b-4f98-92fa-38b52981b6de", "11"
				if mode == "boot" {
					i.Key, i.Scope = "boot:"+i.BootID+":11:8:32", "boot"
				}
				manager := New(r, t.TempDir())
				old := plan(t, manager, request)
				switch change {
				case "boot":
					i.BootID = "f3429b87-f81b-4f98-92fa-38b52981b6df"
				case "disk-instance":
					i.DiskSequence = "12"
				case "geometry":
					r.s.Resources[0].Revision = "different-geometry"
				}
				writes := 0
				_, err := manager.Submit(context.Background(), old, "old-identity", true, []Step{{Name: "write", Run: func(context.Context) error { writes++; return nil }}})
				if err == nil || writes != 0 {
					t.Fatal("changed physical instance accepted old signed plan", err, writes)
				}
				history, err := manager.List()
				if err != nil || len(history) != 0 {
					t.Fatal("refusal created a task", history, err)
				}
			})
		}
	}
}
