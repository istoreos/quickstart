package inventory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestUsageRevisionBindsReferencesButNotAutostartAndDoesNotExposeOptions(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	raw := "package dockerd\nconfig globals 'globals'\n option data_root '/mnt/data/docker'\npackage fstab\nconfig mount 'data'\n option uuid 'fs-one'\n option target '/mnt/data'\n option enabled '1'\n option options 'password=not-for-snapshot'\n"
	h.outputs["uci"] = raw
	c := New(h)
	first := c.Snapshot(context.Background(), true)
	if first.UsageRevision == "" || len(first.UsageFacts) != 2 {
		t.Fatal(first.UsageRevision, first.UsageFacts)
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "not-for-snapshot") || strings.Contains(string(encoded), "usageFacts") {
		t.Fatal("private input exposed")
	}
	h.outputs["uci"] = strings.Replace(raw, "option enabled '1'", "option enabled '0'", 1)
	second := c.Snapshot(context.Background(), true)
	if first.UsageRevision != second.UsageRevision || len(second.UsageFacts) != 2 {
		t.Fatal("autostart flag changed reference identity")
	}
	h.outputs["uci"] = strings.Replace(raw, "/mnt/data/docker", "/mnt/other/docker", 1)
	third := c.Snapshot(context.Background(), true)
	if third.UsageRevision == first.UsageRevision {
		t.Fatal("application path change not bound")
	}
}
