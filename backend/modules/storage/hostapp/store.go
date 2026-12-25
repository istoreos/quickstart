package hostapp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
)

type Store struct {
	Path       string
	VGListPath string // Optional in fixtures; enabled for the production state.
}

func (s Store) vgListPath() string {
	if s.VGListPath != "" {
		return s.VGListPath
	}
	if s.Path == StatePath {
		return hotplug.HostAppVGListPath
	}
	return ""
}

func stateVGs(s State) []string {
	if s.Pool == nil || s.Pool.VGUUID == "" {
		return nil
	}
	return []string{s.Pool.VGUUID}
}

func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func validState(s State) bool {
	if s.Version != 1 || !appvolume.ValidBinding(s.Management) {
		return false
	}
	switch s.Phase {
	case "preparing", "configured", "starting", "active":
	default:
		return false
	}
	if s.Pool != nil {
		p := s.Pool
		if p.Name == "" || p.SourceID == "" || p.Identity == "" || p.PVUUID == "" || p.VGUUID == "" || p.VGName == "" || p.ThinUUID == "" {
			return false
		}
	}
	return true
}
func (s Store) Load() (State, []byte, error) {
	var state State
	dir, err := appmount.Open(filepath.Dir(s.Path), false)
	if os.IsNotExist(err) {
		return state, nil, nil
	}
	if err != nil {
		return state, nil, err
	}
	defer dir.Close()
	info, err := os.Lstat(s.Path)
	if os.IsNotExist(err) {
		return state, nil, nil
	}
	if err != nil {
		return state, nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 128*1024 {
		return state, nil, errors.New("LIGHTHOST_STATE_UNTRUSTED")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return state, nil, err
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(info, current) {
		return state, nil, errors.New("LIGHTHOST_STATE_CHANGED")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 128*1024+1))
	if err != nil {
		return state, nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(&state); err != nil {
		return state, nil, err
	}
	if d.Decode(new(any)) != io.EOF || !validState(state) {
		return state, nil, errors.New("LIGHTHOST_STATE_INVALID")
	}
	return state, raw, nil
}

// Save runs under the host storage lease; compare again before the atomic
// replacement. The bounded root-only record authorizes only explicit QuickStart operations.
func (s Store) Save(state State, previous []byte) ([]byte, error) {
	if !validState(state) {
		return nil, errors.New("LIGHTHOST_STATE_INVALID")
	}
	dir, err := appmount.Open(filepath.Dir(s.Path), true)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	priorState, raw, err := s.Load()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, previous) {
		return nil, errors.New("LIGHTHOST_STATE_CHANGED")
	}
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err = json.Marshal(state)
	if err != nil || len(raw) > 128*1024 {
		return nil, errors.New("LIGHTHOST_STATE_TOO_LARGE")
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".lighthost-state-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return nil, err
	}
	_, actual, err := s.Load()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(actual, previous) {
		return nil, errors.New("LIGHTHOST_STATE_CHANGED")
	}
	vgList := s.vgListPath()
	if vgList != "" {
		if actual == nil {
			old, readErr := hotplug.ReadOwnedVGList(vgList)
			if readErr != nil {
				return nil, readErr
			}
			if len(old) != 0 {
				return nil, errors.New("LIGHTHOST_STATE_MISSING_WITH_PROTECTED_VGS")
			}
		}
		if err = hotplug.StageOwnedVGList(vgList, stateVGs(priorState), stateVGs(state)); err != nil {
			return nil, err
		}
	}
	if err = os.Rename(f.Name(), s.Path); err != nil {
		return nil, err
	}
	if err = dir.Sync(); err != nil {
		return nil, err
	}
	if vgList != "" {
		if err = hotplug.PublishOwnedVGList(vgList, stateVGs(state)); err != nil {
			return nil, err
		}
	}
	return raw, nil
}
