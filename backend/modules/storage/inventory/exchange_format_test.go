package inventory

import (
	"context"
	"testing"
)

func TestExchangeFormatComponentsAreDetectedIndependently(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	h.tools["mkfs.exfat"] = true
	h.tools["mkntfs"] = true
	s := New(h).Snapshot(context.Background(), true)
	if !s.Has("format:exfat") || !s.Has("editor-format:exfat") || !s.Has("format:ntfs") || s.Has("editor-format:ntfs") {
		t.Fatalf("formatter dependencies were conflated: %+v", s.Capabilities)
	}
	h.tools["ntfslabel"] = true
	s = New(h).Snapshot(context.Background(), true)
	if !s.Has("editor-format:ntfs") {
		t.Fatal("complete NTFS formatter remained unavailable")
	}
	h.tools["mkfs.exfat"] = false
	s = New(h).Snapshot(context.Background(), true)
	if s.Has("editor-format:exfat") || !s.Has("editor-format:ntfs") {
		t.Fatal("missing exFAT component affected NTFS", s.Capabilities)
	}
}
