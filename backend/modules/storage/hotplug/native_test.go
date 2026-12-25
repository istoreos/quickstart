package hotplug

import (
	"io"
	"strings"
	"testing"
)

func TestProtocolOutputLimitCannotBeBypassedByIOCopy(t *testing.T) {
	output := &protocolOutput{}
	// os/exec copies from a pipe. LimitedReader has no WriterTo method, so
	// this also catches an accidentally promoted, unbounded ReadFrom method.
	_, err := io.Copy(output, io.LimitReader(strings.NewReader(strings.Repeat("x", 4096)), 4096))
	if err == nil || output.Len() > 256 {
		t.Fatal("protocol output limit bypassed", output.Len(), err)
	}
}

func TestFirmwarePolicyMarkerNeedsRealSystemCalls(t *testing.T) {
	mount := []byte(firmwareDemo(t, "10-mount"))
	port := []byte(firmwareDemo(t, "09-blockmount"))
	if !validFirmwareHook(mount) || !validFirmwarePortHook(port) {
		t.Fatal("reference policy contract was rejected")
	}
	legacyMount := []byte(strings.Replace(string(mount), firmwareHookMarkerV4, "# quickstart-hotplug-policy-v3:", 1))
	legacyPort := []byte(strings.Replace(string(port), firmwarePortMarkerV4, "# quickstart-hotplug-port-v3:", 1))
	if validFirmwareHook(legacyMount) || validFirmwarePortHook(legacyPort) {
		t.Fatal("retired firmware policy was accepted")
	}
	if validFirmwareHook(append(mount, []byte("# storage-hotplug-skip.list")...)) ||
		validFirmwarePortHook(append(port, []byte("# storage-hotplug-skip.list")...)) {
		t.Fatal("v4 policy still depends on the retired list")
	}
	if validFirmwareHook([]byte(firmwareHookMarkerV4+" only a marker\n")) ||
		validFirmwarePortHook([]byte(firmwarePortMarkerV4+" only a marker\n")) {
		t.Fatal("a marker alone authorized storage editing")
	}
	if validFirmwareHook([]byte(strings.ReplaceAll(string(mount), "/usr/libexec/block-hotplug-policy block", "/usr/sbin/quickstart storage-guard block-hotplug"))) ||
		validFirmwarePortHook([]byte(strings.ReplaceAll(string(port), "/usr/libexec/block-hotplug-policy port", "/usr/sbin/quickstart storage-guard block-hotplug"))) {
		t.Fatal("a system hook still executing Quickstart was accepted")
	}
}
