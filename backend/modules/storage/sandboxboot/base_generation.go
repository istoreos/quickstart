package sandboxboot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

const baseGenerationPath = BaseControl + "/root-base-generation.json"

var errBaseGeneration = errors.New("ROOT_BASE_GENERATION_UNKNOWN: 基础代次未核实，保留原记录并暂停修改")

// Every new v5 image must provision an initial record in its private base
// control. Runtime sampling NEVER invents one when it is missing. Neither
// root snapshots nor replacement maintenance intents contain this authority.
// It names a base, not a root-volume permission or a rollback guarantee.
type baseGeneration struct {
	Version    int    `json:"version"`
	Kind       string `json:"kind"`
	FirmwareID string `json:"firmwareId"`
	BaseUUID   string `json:"baseUuid"`
	TaskID     string `json:"taskId"`
	RootTaskID string `json:"rootTaskId,omitempty"`
	TreeSHA256 string `json:"treeSHA256,omitempty"`
}

func (g baseGeneration) valid() bool {
	if g.Version != 1 || !digestPattern.MatchString(g.FirmwareID) || !baseUUIDPattern.MatchString(g.BaseUUID) || !digestPattern.MatchString(g.TaskID) {
		return false
	}
	if g.Kind == "initial" {
		return g.TaskID == g.FirmwareID && g.RootTaskID == "" && g.TreeSHA256 == ""
	}
	return g.Kind == "commit" && digestPattern.MatchString(g.RootTaskID) && g.TaskID != g.RootTaskID && digestPattern.MatchString(g.TreeSHA256)
}

type baseGenerationStore struct{ Path string }

// Admission also checks before the first sandbox format/enable. A missing v5
// provision is a closed capability, never a reason to initialize a new record.
func CheckBaseProvision(fw Firmware, baseUUID string) error {
	return checkBaseProvision(fw, baseUUID, baseGenerationStore{})
}
func checkBaseProvision(fw Firmware, baseUUID string, store baseGenerationStore) error {
	if fw.Validate() != nil {
		return errBaseGeneration
	}
	if !fw.RootCommitCapable() {
		return nil
	}
	if !baseUUIDPattern.MatchString(baseUUID) {
		return errBaseGeneration
	}
	_, _, err := store.load(ownership.SandboxRoot{FirmwareID: fw.ID(), BaseUUID: baseUUID})
	return err
}

func (s baseGenerationStore) store() statefile.Store {
	p := s.Path
	if p == "" {
		p = baseGenerationPath
	}
	return statefile.Store{Path: p, Limit: 4096}
}
func (s baseGenerationStore) load(root ownership.SandboxRoot) (baseGeneration, []byte, error) {
	var g baseGeneration
	raw, e := s.store().Load(&g)
	if e != nil || raw == nil || !g.valid() || g.FirmwareID != root.FirmwareID || g.BaseUUID != root.BaseUUID {
		return g, raw, errBaseGeneration
	}
	return g, raw, nil
}

// Only offline image provisioning may call this. The runtime has no seed or
// repair endpoint, and an existing record cannot be replaced by a baseline.
func (s baseGenerationStore) seed(firmwareID, baseUUID string) ([]byte, error) {
	g := baseGeneration{Version: 1, Kind: "initial", FirmwareID: firmwareID, BaseUUID: baseUUID, TaskID: firmwareID}
	if !g.valid() {
		return nil, errBaseGeneration
	}
	var old baseGeneration
	raw, e := s.store().Load(&old)
	if e != nil || raw != nil {
		return nil, errBaseGeneration
	}
	return s.store().Save(g, nil)
}
func generationDigest(tree, generation string) string {
	h := sha256.New()
	baseField(h, "quickstart-base-upper-generation-v1")
	baseField(h, generation)
	baseField(h, tree)
	return hex.EncodeToString(h.Sum(nil))
}
func baseWithGeneration(fw Firmware, root ownership.SandboxRoot, tree baseTreeSample, store baseGenerationStore) (BaseIdentity, error) {
	var empty BaseIdentity
	if fw.Validate() != nil || fw.ID() != root.FirmwareID || !digestPattern.MatchString(tree.digest) || tree.objects < 1 {
		return empty, errBaseGeneration
	}
	result := BaseIdentity{Version: 1, FirmwareID: root.FirmwareID, BaseUUID: root.BaseUUID, Digest: tree.digest, Objects: tree.objects, Bytes: tree.bytes}
	if fw.RootCommitCapable() {
		g, _, e := store.load(root)
		if e != nil {
			return empty, e
		}
		result.Digest = generationDigest(tree.digest, g.TaskID)
	}
	return result, result.Validate()
}

// Publishing needs the owner's COMPLETE actual-base readback and its durable
// base-verified intent. A staged plan, old result or requested task is no proof.
func (s baseGenerationStore) publish(fw Firmware, r MaintenanceIntent, proof commitInstallProof, previous []byte) ([]byte, error) {
	if fw.Validate() != nil || !fw.RootCommitCapable() || fw.ID() != r.Root.FirmwareID || r.Validate() != nil || r.Action != "commit" || r.Phase != "armed" || r.Commit.Phase != "base-verified" || !r.Commit.BaseVerified() || len(previous) == 0 {
		return nil, errBaseGeneration
	}
	p := r.Commit.Progress
	if proof.Plan.SourceSHA256 != p.SourceSHA256 || proof.Plan.TargetSHA256 != p.TargetSHA256 || proof.Plan.Objects != p.Objects || uint64(proof.BaseTree.objects) != p.Objects || proof.Plan.Bytes != proof.BaseTree.bytes || !digestPattern.MatchString(proof.BaseTree.digest) {
		return nil, errBaseGeneration
	}
	expected := BaseIdentity{Version: 1, FirmwareID: r.Root.FirmwareID, BaseUUID: r.Root.BaseUUID, Digest: generationDigest(proof.BaseTree.digest, r.TaskID), Objects: proof.BaseTree.objects, Bytes: proof.BaseTree.bytes}
	if expected.Validate() != nil || p.ResultBase == nil || *p.ResultBase != expected {
		return nil, errBaseGeneration
	}
	old, actual, e := s.load(r.Root)
	if e != nil || !bytes.Equal(actual, previous) {
		return nil, errBaseGeneration
	}
	next := baseGeneration{Version: 1, Kind: "commit", FirmwareID: r.Root.FirmwareID, BaseUUID: r.Root.BaseUUID, TaskID: r.TaskID, RootTaskID: r.Root.TaskID, TreeSHA256: proof.BaseTree.digest}
	if !next.valid() || old.TaskID == next.TaskID && old != next {
		return nil, errBaseGeneration
	}
	return s.store().Save(next, previous)
}
