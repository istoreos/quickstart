package inventory

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type installHost struct {
	*fixtureHost
	installErr error
}

func (h installHost) ReadFile(path string) ([]byte, error) {
	if path == "/etc/init.d/lighthost" {
		return []byte("installed"), h.installErr
	}
	return h.fixtureHost.ReadFile(path)
}

type disabledLightHost struct{ installHost }

func (h disabledLightHost) Output(ctx context.Context, tool string, args ...string) ([]byte, error) {
	if tool == "incus" {
		return nil, errors.New("exit status 1")
	}
	return h.fixtureHost.Output(ctx, tool, args...)
}

func TestDisabledLightHostDoesNotExposeIncusProcessFailure(t *testing.T) {
	h := disabledLightHost{installHost{fixtureHost: host(`{"blockdevices":[]}`)}}
	h.files["/etc/config/lighthost"] = "config lighthost\n\toption enabled '0'\n\toption data_dir ''\n"
	s := Snapshot{SampledAt: timestamp(), Capabilities: []Capability{{Feature: "lighthost"}}}
	New(h).incus(context.Background(), &s)
	if len(s.Sources) != 1 || s.Sources[0].ID != "incus" || s.Sources[0].ReadState != Unavailable {
		t.Fatal(s.Sources)
	}
	if strings.Contains(s.Sources[0].LastError, "exit status") || s.Sources[0].LastError != "LightHost 尚未启用，Incus 存储来源未读取" {
		t.Fatal(s.Sources[0])
	}
	if got := s.Capabilities[0]; got.State != "disabled" || got.ReasonCode != "OWNER_DISABLED" || got.Message != "LightHost 尚未启用" {
		t.Fatal(got)
	}
}

func TestLightHostAbsentIsDifferentFromInstallProbeFailure(t *testing.T) {
	for _, test := range []struct {
		err         error
		state, code string
	}{
		{os.ErrNotExist, "missing", "OWNER_NOT_INSTALLED"},
		{os.ErrPermission, "failed", "OWNER_INSTALL_CHECK_FAILED"},
		{nil, "unknown", "OWNER_NOT_READY"},
	} {
		h := installHost{host(`{"blockdevices":[]}`), test.err}
		s := Snapshot{Capabilities: []Capability{{Feature: "lighthost"}}}
		New(h).incus(context.Background(), &s)
		if s.Capabilities[0].State != test.state || s.Capabilities[0].ReasonCode != test.code {
			t.Fatal(s.Capabilities)
		}
	}
}
