package inventory

import (
	"context"
	"testing"
	"time"
)

func TestToolDescendantCannotKeepReadProbeAliveAfterDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, e := (SystemHost{}).Output(ctx, "/bin/sh", "-c", "sleep 1 &")
	if e == nil || time.Since(started) > 500*time.Millisecond {
		t.Fatalf("probe did not terminate at its deadline: elapsed=%s error=%v", time.Since(started), e)
	}
}
