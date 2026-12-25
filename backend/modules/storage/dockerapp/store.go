package dockerapp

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
)

type Store struct{ Path string }

func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func validBinding(b Binding) bool {
	return b.ResourceID != "" && b.Identity != "" && b.UUID != "" && len(b.Ancestry) > 0 && len(b.Ancestry) <= 64 && appmount.Clean(b.Path) && appmount.Clean(b.MountPoint) && appmount.Within(b.Path, b.MountPoint) && filepath.IsAbs(b.MountRoot)
}
func validParameters(p Parameters) bool {
	if !validBinding(p.Source) || !validBinding(p.Target) || !validMode(p.Mode) || len(p.TargetContainerIDs) > 1024 {
		return false
	}
	if p.TargetContents != "" && p.TargetContents != "empty" && p.TargetContents != "docker" && p.TargetContents != "other" {
		return false
	}
	switch effectiveMode(p.Mode) {
	case "copy":
		return p.BackupPath == "" && len(p.TargetContainerIDs) == 0 && (p.TargetContents == "" || p.TargetContents == "empty")
	case "switch":
		return p.BackupPath == "" && (p.TargetContents == "empty" || p.TargetContents == "docker") && (p.TargetContents == "docker" || len(p.TargetContainerIDs) == 0)
	case "replace":
		return validBackupPath(p.Target.Path, p.BackupPath) && (p.TargetContents == "docker" || p.TargetContents == "other") && len(p.TargetContainerIDs) == 0
	}
	return false
}
func validPhase(p string) bool {
	switch p {
	case "blocked", "staging", "stopped", "copying", "copied", "verified", "switching", "switched", "starting", "active":
		return true
	}
	return false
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
		return state, nil, errors.New("DOCKER_STATE_UNTRUSTED")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return state, nil, err
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(info, current) {
		return state, nil, errors.New("DOCKER_STATE_CHANGED")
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
	if d.Decode(new(any)) != io.EOF || state.Version != 1 || !validPhase(state.Phase) || !validParameters(state.Parameters) {
		return state, nil, errors.New("DOCKER_STATE_INVALID")
	}
	return state, raw, nil
}

// Save runs under the host storage lease; compare again before the atomic
// replacement. The bounded root-only record authorizes only explicit QuickStart operations.
func (s Store) Save(state State, previous []byte) ([]byte, error) {
	if state.Version != 1 || !validPhase(state.Phase) || !validParameters(state.Parameters) {
		return nil, errors.New("DOCKER_STATE_INVALID")
	}
	dir, err := appmount.Open(filepath.Dir(s.Path), true)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	_, raw, err := s.Load()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, previous) {
		return nil, errors.New("DOCKER_STATE_CHANGED")
	}
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err = json.Marshal(state)
	if err != nil || len(raw) > 128*1024 {
		return nil, errors.New("DOCKER_STATE_TOO_LARGE")
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".docker-state-*")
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
		return nil, errors.New("DOCKER_STATE_CHANGED")
	}
	if err = os.Rename(f.Name(), s.Path); err != nil {
		return nil, err
	}
	if err = dir.Sync(); err != nil {
		return nil, err
	}
	return raw, nil
}
