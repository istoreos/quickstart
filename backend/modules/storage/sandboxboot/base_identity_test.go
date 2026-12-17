package sandboxboot

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestBaseCompatibilityRequiresActualLowerContentAndVerifiedIdentity(t *testing.T) {
	base := BaseIdentity{Version: 1, FirmwareID: strings.Repeat("a", 64), BaseUUID: "11111111-1111-4111-8111-111111111111", Digest: strings.Repeat("b", 64), Objects: 3, Bytes: 24}
	if !base.Compatible(base) {
		t.Fatal("same actual base refused")
	}
	for _, change := range []string{"content", "firmware", "filesystem", "unknown", "version", "incomplete"} {
		other := base
		switch change {
		case "content":
			other.Digest = strings.Repeat("c", 64)
		case "firmware":
			other.FirmwareID = strings.Repeat("c", 64)
		case "filesystem":
			other.BaseUUID = "22222222-2222-4222-8222-222222222222"
		case "unknown":
			other.Digest = ""
		case "version":
			other.Version = 0
		case "incomplete":
			other.Objects = 0
		}
		if base.Compatible(other) {
			t.Fatal("unsafe base accepted", change)
		}
	}
	if _, err := SampleBase(context.Background(), ownership.SandboxRoot{}); err == nil {
		t.Fatal("native base proof accepted without the owning host lease")
	}
}

func TestBaseProofRejectsNestedMountsEvenInsideExcludedAuthority(t *testing.T) {
	for _, target := range []string{"/overlay/upper", "/overlay/upper/etc", "/overlay/upper/etc/quickstart/storage", "/overlay/upper/etc/quickstart/sandbox/file", `/overlay/upper/a\040b`} {
		if err := baseUpperMounts([]byte("1 0 8:3 / " + target + " rw - ext4 /dev/sda3 rw\n")); err == nil {
			t.Fatal("nested override was ignored", target)
		}
	}
	if err := baseUpperMounts([]byte("1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 0 8:3 /etc/quickstart/storage /etc/quickstart/storage rw - ext4 /dev/sda3 rw\n")); err != nil {
		t.Fatal("normal external control bind mistaken for a base override", err)
	}
}
