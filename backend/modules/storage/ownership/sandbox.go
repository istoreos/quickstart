package ownership

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

// SandboxPath is deliberately outside the root upper that can be restored.
// This association reserves a generic volume; it never changes its purpose.
const SandboxPath = "/overlay/upper/etc/quickstart/sandbox/root.json"
const SandboxProtocol = "quickstart-root-sandbox-v1"

type SandboxRoot struct {
	Version        int    `json:"version"`
	Phase          string `json:"phase"`
	TaskID         string `json:"taskId"`
	BeforeBootID   string `json:"beforeBootId"`
	ObservedBootID string `json:"observedBootId,omitempty"`
	FirmwareID     string `json:"firmwareId"`
	BaseUUID       string `json:"baseUuid"`
	Pool           Pool   `json:"pool"`
	Volume         Volume `json:"volume"`
	UpdatedAt      string `json:"updatedAt"`
}

var sandboxUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var sandboxDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s SandboxRoot) Validate() error {
	if s.Version != 1 || !sandboxDigest.MatchString(s.TaskID) || !sandboxDigest.MatchString(s.FirmwareID) || !sandboxUUID.MatchString(s.BeforeBootID) || !sandboxUUID.MatchString(s.BaseUUID) || s.ObservedBootID != "" && !sandboxUUID.MatchString(s.ObservedBootID) {
		return errors.New("SANDBOX_CONTROL_INVALID")
	}
	switch s.Phase {
	case "initializing", "prepared", "boot-requested", "active", "boot-failed", "exited":
	default:
		return errors.New("SANDBOX_CONTROL_PHASE_INVALID")
	}
	if s.Phase == "active" && (s.ObservedBootID == "" || s.ObservedBootID == s.BeforeBootID) {
		return errors.New("SANDBOX_BOOT_NOT_CONFIRMED")
	}
	if _, err := time.Parse(time.RFC3339Nano, s.UpdatedAt); err != nil {
		return errors.New("SANDBOX_CONTROL_TIME_INVALID")
	}
	if s.Volume.Purpose != "generic" || s.Volume.Initialization != "raw" || s.Volume.State != "ready" || s.Volume.UUID == "" || !sandboxUUID.MatchString(s.Volume.FSUUID) || s.Pool.State != "ready" {
		return errors.New("SANDBOX_GENERIC_VOLUME_REQUIRED")
	}
	if s.LoopSource() {
		return errors.New("SANDBOX_LOOP_BOOT_UNPROVEN")
	}
	return (Registry{Version: 1, Pools: []Pool{s.Pool}, Volumes: []Volume{s.Volume}}).Validate()
}

func DecodeSandboxRoot(raw []byte) (SandboxRoot, error) {
	var result SandboxRoot
	if len(raw) > 64*1024 {
		return result, errors.New("SANDBOX_CONTROL_TOO_LARGE")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return result, errors.New("SANDBOX_CONTROL_TRAILING_DATA")
	}
	return result, result.Validate()
}

type SandboxStore struct{ Path string }

func (s SandboxStore) store() statefile.Store {
	path := s.Path
	if path == "" {
		path = SandboxPath
	}
	return statefile.Store{Path: path, Limit: 64 * 1024}
}
func (s SandboxStore) Load() (*SandboxRoot, []byte, error) {
	var result SandboxRoot
	raw, err := s.store().Load(&result)
	if err != nil || raw == nil {
		return nil, raw, err
	}
	if err = result.Validate(); err != nil {
		return nil, raw, err
	}
	return &result, raw, nil
}
func (s SandboxStore) Save(root SandboxRoot, expected []byte) ([]byte, error) {
	if err := root.Validate(); err != nil {
		return nil, err
	}
	return s.store().Save(root, expected)
}

func (s SandboxStore) RemoveExited(root SandboxRoot, expected []byte) error {
	if root.Validate() != nil || root.Phase != "exited" {
		return errors.New("SANDBOX_RELEASE_STOPPED_CONTROL_REQUIRED")
	}
	actual, raw, err := s.Load()
	if err != nil {
		return err
	}
	if actual == nil || *actual != root || !bytes.Equal(raw, expected) {
		return errors.New("SANDBOX_RELEASE_CONTROL_CHANGED")
	}
	return s.store().Remove(expected)
}

func (s SandboxRoot) ConsumerID() string { return "app:sandbox:" + s.Volume.ID }
func (s SandboxRoot) LoopSource() bool {
	for _, key := range []string{s.Pool.Source.Key, s.Pool.Source.ParentKey} {
		if strings.HasPrefix(key, "test-image:") || strings.HasPrefix(key, "file-image:") || strings.HasPrefix(key, "loop:") {
			return true
		}
	}
	return false
}
