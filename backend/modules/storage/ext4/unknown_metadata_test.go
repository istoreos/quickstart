package ext4

import (
	"context"
	"os"
	"testing"
)

func TestUnknownMetadataProofChangesWithResidualEdgeBytes(t *testing.T) {
	const size = 32 * 1024 * 1024
	file, err := os.CreateTemp(t.TempDir(), "device-")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if _, err = probeUnknownMetadataFD(context.Background(), file, size); err == nil || err.Error() != "UNKNOWN_INITIALIZE_ALREADY_EMPTY" {
		t.Fatalf("blank source was offered for residual initialization: %v", err)
	}
	if _, err = file.WriteAt([]byte{0x41}, size-1); err != nil {
		t.Fatal(err)
	}
	before, err := probeUnknownMetadataFD(context.Background(), file, size)
	if err != nil || len(before) != 64 {
		t.Fatalf("residual source not recognized: %v", err)
	}
	if _, err = file.WriteAt([]byte{0x42}, size-1); err != nil {
		t.Fatal(err)
	}
	after, err := probeUnknownMetadataFD(context.Background(), file, size)
	if err != nil || after == before {
		t.Fatalf("changed metadata reused signed proof: %v", err)
	}
}
