package dockerapp

import (
	"context"
	"testing"
)

func TestMissingTargetMayBePlannedButNeverPassesRuntimeMountCheck(t *testing.T) {
	r := &testReader{s: fixture()}
	r.s.Resources[3].Mounts = nil
	b, err := proof(r.s, "fs:new", "/tmp/quickstart-m06-missing-fs-012345/docker", "/tmp/quickstart-m06-missing-fs-012345", "/", true)
	if err != nil {
		t.Fatal(err)
	}
	n := Native{Reader: r}
	if _, err = n.Check(context.Background(), b, false); err == nil {
		t.Fatal("missing filesystem admitted for Docker startup")
	}
	if free, err := n.Check(context.Background(), b, true); err != nil || free != nil {
		t.Fatalf("unmounted plan must leave free capacity unknown: %v %v", free, err)
	}
}

func TestReadOnlyMigrationSourceCanHaveUnreliableHardwareSerialWithoutAdmittingSuchTarget(t *testing.T) {
	s, _, r, _ := setup(t)
	r.s.Resources[0].Identity.Reliable = false
	r.s.Resources[1].Identity.Reliable = false
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); err != nil {
		t.Fatal(err)
	}
	r.s.Resources[2].Identity.Reliable = false
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); err == nil {
		t.Fatal("unreliable destination accepted")
	}
}

func TestAttachedFilesystemExpansionKeepsBindingButShrinkIsRejected(t *testing.T) {
	r := &testReader{s: fixture()}
	b, e := proof(r.s, "fs:new", "/mnt/new/docker", "/mnt/new", "/", true)
	if e != nil {
		t.Fatal(e)
	}
	r.s.Resources[3].Capacity.FilesystemBytes = textPointer("2147483648")
	if e = checkProof(r.s, b, true); e != nil {
		t.Fatal("completed growth invalidated app startup", e)
	}
	r.s.Resources[3].Capacity.FilesystemBytes = textPointer("536870912")
	if e = checkProof(r.s, b, true); e == nil {
		t.Fatal("unexpected filesystem shrink admitted")
	}
}
