package ext4

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestOnlineGrowRejectsBeforeTouchingWrongDevice(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "ordinary-file")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString("preserve ordinary file"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ path, code string }{
		{"/", "MOUNT_PATH"},
		{"/mnt/data/../elsewhere", "MOUNT_PATH"},
		{"/mnt/data", "EXT4_GROW_BLOCK_REQUIRED"},
	} {
		err := GrowMounted(context.Background(), file, test.path, "unused", 268435456)
		if err == nil || !strings.Contains(err.Error(), test.code) {
			t.Fatalf("%s: %v", test.path, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := GrowMounted(ctx, file, "/mnt/data", "unused", 268435456); err != context.Canceled {
		t.Fatalf("canceled: %v", err)
	}
	raw, err := os.ReadFile(file.Name())
	if err != nil || string(raw) != "preserve ordinary file" {
		t.Fatalf("ordinary file changed: %q %v", raw, err)
	}
}
