package sandboxboot

import (
	"errors"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

// Outside upper/work and therefore outside every root clear. This is a block
// on root activation, never permission to restart or resume a partial effect.
const commitFenceName = ".quickstart-root-commit.json"

type commitFence struct {
	Version    int    `json:"version"`
	TaskID     string `json:"taskId"`
	RootTaskID string `json:"rootTaskId"`
	BootID     string `json:"bootId"`
	Volume     Marker `json:"volume"`
}

func expectedCommitFence(r MaintenanceIntent) commitFence {
	return commitFence{Version: 1, TaskID: r.TaskID, RootTaskID: r.Root.TaskID, BootID: r.Commit.BootID, Volume: VolumeMarker(r.Root)}
}

type commitFenceStore struct{ Path string }

func (s commitFenceStore) store() statefile.Store {
	p := s.Path
	if p == "" {
		p = filepath.Join(Stage, commitFenceName)
	}
	return statefile.Store{Path: p, Limit: 4096}
}

func (s commitFenceStore) load() (*commitFence, []byte, error) {
	var f commitFence
	raw, err := s.store().Load(&f)
	if err != nil || raw == nil {
		return nil, raw, err
	}
	if f.Version != 1 || !digestPattern.MatchString(f.TaskID) || !digestPattern.MatchString(f.RootTaskID) || f.TaskID == f.RootTaskID || !baseUUIDPattern.MatchString(f.BootID) || f.Volume.Version != 1 || f.Volume.Protocol != ownership.SandboxProtocol || f.Volume.PoolID == "" || f.Volume.VGUUID == "" || f.Volume.LVUUID == "" || !baseUUIDPattern.MatchString(f.Volume.FSUUID) {
		return nil, raw, errors.New("ROOT_COMMIT_FENCE_UNKNOWN")
	}
	return &f, raw, nil
}

func (s commitFenceStore) create(r MaintenanceIntent) error {
	if r.Validate() != nil || r.Action != "commit" || r.Phase != "armed" || r.Commit.Phase != "staging" {
		return errors.New("ROOT_COMMIT_FENCE_OWNER_REQUIRED")
	}
	f, raw, err := s.load()
	if err != nil || f != nil || raw != nil {
		return errors.Join(err, errors.New("ROOT_COMMIT_FENCE_ALREADY_PRESENT"))
	}
	_, err = s.store().Save(expectedCommitFence(r), nil)
	return err
}

// Without the original owner ANY fence blocks activation, including a valid
// one naming another task, a writable/symlink record or an unknown schema.
func (s commitFenceStore) check(r *MaintenanceIntent) error {
	f, _, err := s.load()
	if err != nil {
		return err
	}
	if r == nil {
		if f != nil {
			return errors.New("ROOT_COMMIT_UNFINISHED_VOLUME_BLOCKED")
		}
		return nil
	}
	if r.Validate() != nil || r.Action != "commit" || !sameFence(f, expectedCommitFence(*r)) {
		return errors.New("ROOT_COMMIT_FENCE_CHANGED")
	}
	return nil
}

func sameFence(f *commitFence, expected commitFence) bool { return f != nil && *f == expected }

// The caller has just synchronized and read back both original directories as
// empty. Only its complete cleanup proof can remove the block; a base-readback
// proof alone is insufficient. There is no public cleanup endpoint.
func (s commitFenceStore) finish(r MaintenanceIntent, cleanup rootResetProgress) error {
	if r.Validate() != nil || r.Action != "commit" || r.Phase != "armed" || r.Commit.Phase != "clearing" || !r.Commit.BaseVerified() || r.Commit.Cleanup == nil || r.Commit.Cleanup.Objects != cleanup.Objects || r.Commit.Cleanup.ManifestSHA256 != cleanup.ManifestSHA256 || cleanup.RemovedObjects != cleanup.Objects {
		return errors.New("ROOT_COMMIT_FENCE_CLEANUP_UNVERIFIED")
	}
	f, raw, err := s.load()
	if err != nil || !sameFence(f, expectedCommitFence(r)) {
		return errors.Join(err, errors.New("ROOT_COMMIT_FENCE_CHANGED"))
	}
	return s.store().Remove(raw)
}
