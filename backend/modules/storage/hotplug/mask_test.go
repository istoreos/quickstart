package hotplug

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaskMountAtSelectsTopMountAndVerifiesReadOnly(t *testing.T) {
	const info = "1 0 0:1 / / rw - overlay overlay rw\n" +
		"42 1 0:2 / /etc/hotplug.d/block rw - tmpfs tmpfs rw\n" +
		"43 42 0:3 / /etc/hotplug.d/block ro,nosuid,nodev,noexec - tmpfs quickstart-mask-0123456789abcdef0123456789abcdef ro\n"
	mount, err := maskMountAt(info, "/etc/hotplug.d/block")
	if err != nil || mount == nil || mount.ID != 43 || mount.Type != "tmpfs" || mount.Source != "quickstart-mask-0123456789abcdef0123456789abcdef" || !mount.ReadOnly {
		t.Fatal("top read-only mask not identified", mount, err)
	}
	if other, err := maskMountAt(info, "/etc/hotplug.d/usb"); err != nil || other != nil {
		t.Fatal("unrelated mount misidentified", other, err)
	}
}

func TestMaskIdentityRejectsForeignMountDuringZeroIDWindow(t *testing.T) {
	state := maskState{Token: "0123456789abcdef0123456789abcdef", Parent: "loop7", Parents: []string{"loop7"}}
	if ownedMaskMount(state, &maskMount{ID: 43, Type: "tmpfs", Source: "tmpfs", ReadOnly: true}) {
		t.Fatal("foreign tmpfs accepted before mount ID was journaled")
	}
	if !ownedMaskMount(state, &maskMount{ID: 43, Type: "tmpfs", Source: maskSource(state.Token), ReadOnly: true}) {
		t.Fatal("own tokened tmpfs was not recoverable before mount ID was journaled")
	}
	state.MountID = 43
	if ownedMaskMount(state, &maskMount{ID: 44, Type: "tmpfs", Source: maskSource(state.Token), ReadOnly: true}) {
		t.Fatal("different mount ID accepted")
	}
	legacy := maskState{Token: state.Token, Parent: "loop7", MountID: 43}
	if !ownedMaskMount(legacy, &maskMount{ID: 43, Type: "tmpfs", Source: "tmpfs", ReadOnly: true}) {
		t.Fatal("old journal with a verified mount ID was rejected")
	}
	legacy.MountID = 0
	if ownedMaskMount(legacy, &maskMount{ID: 43, Type: "tmpfs", Source: "tmpfs", ReadOnly: true}) {
		t.Fatal("old zero-ID journal accepted an unverifiable mount")
	}
}

func TestMaskStateValidatesAllRecoveryParents(t *testing.T) {
	state := maskState{Token: "0123456789abcdef0123456789abcdef", Parent: "loop7", Parents: []string{"loop7", "loop8"}, MountID: 43, Armed: true}
	if !validMaskState(state) {
		t.Fatal("valid multi-device journal rejected")
	}
	for _, parents := range [][]string{{"loop8"}, {"loop7", "loop7"}, {"loop7", "../sda"}} {
		state.Parents = parents
		if validMaskState(state) {
			t.Fatalf("untrusted recovery parents accepted: %v", parents)
		}
	}
	state.Parents = []string{"loop7", "loop8"}
	state.MountID = 0
	if validMaskState(state) {
		t.Fatal("armed zero-ID journal accepted")
	}
}

func TestRestoreMaskDrainsAllParentsBeforeUnmountAndReportsBothFailures(t *testing.T) {
	state := maskState{Token: "0123456789abcdef0123456789abcdef", Parent: "loop7", Parents: []string{"loop7", "loop8"}, MountID: 43, Armed: true}
	fenceFailure, unmountFailure := errors.New("fence failed"), errors.New("unmount failed")
	var events []string
	err := restoreMask(context.Background(), state, func(_ context.Context, current maskState) error {
		events = append(events, "fence:"+current.Parent)
		if current.Parent == "loop7" {
			return fenceFailure
		}
		return nil
	}, func(maskState) error {
		events = append(events, "unmount")
		return unmountFailure
	})
	if got := strings.Join(events, ","); got != "fence:loop7,fence:loop8,unmount" || !errors.Is(err, fenceFailure) || !errors.Is(err, unmountFailure) {
		t.Fatalf("recovery did not drain and report both failures: events=%s err=%v", got, err)
	}
	events = nil
	state.Armed = false
	err = restoreMask(context.Background(), state, func(context.Context, maskState) error {
		events = append(events, "fence")
		return nil
	}, func(maskState) error { events = append(events, "unmount"); return nil })
	if err != nil || strings.Join(events, ",") != "unmount" {
		t.Fatalf("unarmed setup did not restore directly: events=%v err=%v", events, err)
	}
}

func TestMaskFenceAcknowledgesOnlyMatchingNewChange(t *testing.T) {
	dir := t.TempDir()
	request, ack := filepath.Join(dir, "request"), filepath.Join(dir, "ack")
	script := filepath.Join(dir, "fence")
	if err := os.WriteFile(script, []byte(maskFenceScript(request, ack)), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(request, []byte("sdd 100 0123456789abcdef0123456789abcdef\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action, device, seq string
		want                bool
	}{
		{"add", "sdd", "101", false},
		{"change", "sde", "101", false},
		{"change", "sdd", "100", false},
		{"change", "sdd", "101", true},
	} {
		os.Remove(ack)
		cmd := exec.Command("sh", "-c", ". "+script)
		cmd.Env = append(os.Environ(), "ACTION="+tc.action, "DEVNAME="+tc.device, "SEQNUM="+tc.seq)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%+v: %v: %s", tc, err, output)
		}
		raw, err := os.ReadFile(ack)
		if tc.want && (err != nil || strings.TrimSpace(string(raw)) != "0123456789abcdef0123456789abcdef") {
			t.Fatalf("matching change not acknowledged: %+v %v %s", tc, err, raw)
		}
		if !tc.want && !os.IsNotExist(err) {
			t.Fatalf("unrelated event acknowledged: %+v %v %s", tc, err, raw)
		}
	}
}
