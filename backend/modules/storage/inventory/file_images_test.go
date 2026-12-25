package inventory

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"testing"
)

type imageFixture struct {
	*fixtureHost
	images map[string]filebacking.Image
	err    error
}

func (h imageFixture) FileImages() (map[string]filebacking.Image, error) { return h.images, h.err }
func TestImageFactsNameOnlyDiskAndStablyProtectCarrier(t *testing.T) {
	images := map[string]filebacking.Image{}
	for _, id := range []string{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		images[id] = filebacking.Image{ID: id, Name: id, Purpose: "test", Path: "/mnt/carrier/images/" + id, Carrier: filebacking.Carrier{ResourceID: "carrier"}}
	}
	c := New(imageFixture{fixtureHost: host(`{"blockdevices":[]}`), images: images})
	var first string
	for count := 0; count < 50; count++ {
		s := Snapshot{ReadState: Fresh, Resources: []Resource{{ID: "disk", Kind: "disk", Identity: Identity{Key: "file-image:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}, {ID: "range", Kind: "unallocated-range", Identity: Identity{Key: "file-image:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}, {ID: "carrier", Kind: "filesystem"}}}
		c.fileImageFacts(&s)
		if s.Resources[0].Details["imageName"] == "" || s.Resources[1].Details["imageName"] != "" {
			t.Fatal("disk alias leaked into partition/range")
		}
		if len(s.Resources[2].Consumers) != 2 {
			t.Fatal("carrier lost consumers")
		}
		current := digest(s.Resources[2].Consumers)
		if count > 0 && current != first {
			t.Fatal("map order invalidated a stable plan")
		}
		first = current
	}
}
func TestUnreadableImageRegistryKeepsFactsAndDisablesWrites(t *testing.T) {
	c := New(imageFixture{fixtureHost: host(`{"blockdevices":[]}`), err: errors.New("unreadable")})
	s := Snapshot{ReadState: Fresh, Resources: []Resource{{ID: "retained", ReadState: Fresh}}}
	c.fileImageFacts(&s)
	if s.ReadState != Stale || len(s.Resources) != 1 || s.Resources[0].ReadState != Stale || s.Resources[0].Operations[0].Allowed {
		t.Fatal(s)
	}
}
