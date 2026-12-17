package hostapp

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"os"
	"strconv"
	"testing"
)

func TestM07RegisteredPartitionGPTReadOnly(t *testing.T) {
	if os.Getenv("QUICKSTART_M07_VM_READONLY") != "1" {
		t.Skip("explicit dedicated VM readonly fixture only")
	}
	if os.Geteuid() != 0 {
		t.Fatal("VM root required")
	}
	st, _, e := (Store{Path: StatePath}).Load()
	if e != nil || st.Pool == nil {
		t.Fatal(st, e)
	}
	reader := inventory.New(inventory.SystemHost{})
	n := Native{Reader: reader}
	s := reader.Snapshot(context.Background(), true)
	r, ok := s.Resource(st.Pool.SourceID)
	if !ok || r.Kind != "partition" || len(r.Parents) != 1 {
		t.Fatal("registered partition missing")
	}
	parent, ok := s.Resource(r.Parents[0])
	if !ok || parent.Details["blockType"] != "loop" {
		t.Fatal("only task loop fixture")
	}
	if _, e = lvm.QualifiedSource(s, r); e != nil {
		t.Fatal(e)
	}
	digest, e := n.sourceGPT(context.Background(), s, r)
	if e != nil || digest == "" {
		t.Fatal(digest, e)
	}
	extent := *r.Extent
	start, e := strconv.ParseUint(extent.StartSector, 10, 64)
	if e != nil {
		t.Fatal(e)
	}
	extent.StartSector = strconv.FormatUint(start+1, 10)
	r.Extent = &extent
	if _, e = n.sourceGPT(context.Background(), s, r); e == nil {
		t.Fatal("raw GPT accepted changed bounds")
	}
	if _, e = n.Prerequisites(context.Background(), st.Management); e != nil {
		t.Fatal(e)
	}
	t.Log("real GPT CRC/bounds and native owner service prerequisites checked; no writes")
}
