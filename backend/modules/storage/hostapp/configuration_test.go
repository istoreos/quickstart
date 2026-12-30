package hostapp

import "testing"

func TestConfigurationAfterCompletedPoolHandoff(t *testing.T) {
	active := State{ConfigDigest: "original", Phase: "active", Pool: &Pool{Name: "host-pool"}}
	if err := checkConfiguration(active, "vm-setting-changed"); err != nil {
		t.Fatalf("unrelated LightHost setting blocked a completed handoff: %v", err)
	}
	for _, state := range []State{
		{ConfigDigest: "original", Phase: "starting", Pool: active.Pool},
		{ConfigDigest: "original", Phase: "active"},
		{Phase: "active", Pool: active.Pool},
	} {
		if err := checkConfiguration(state, "vm-setting-changed"); err == nil {
			t.Fatalf("unverified or incomplete handoff accepted changed config: %+v", state)
		}
	}
}
