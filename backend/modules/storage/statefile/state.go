// Package statefile stores bounded private JSON under trusted directories.
// Callers serialize updates with the host storage lease; CAS rejects drift.
package statefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

type Store struct {
	Path  string
	Limit int
}

func (s Store) Load(target any) ([]byte, error) {
	if s.Limit <= 0 || !filepath.IsAbs(s.Path) || filepath.Clean(s.Path) != s.Path {
		return nil, errors.New("STATE_PATH_INVALID")
	}
	dir, e := appmount.Open(filepath.Dir(s.Path), false)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer dir.Close()
	info, e := os.Lstat(s.Path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > int64(s.Limit) {
		return nil, errors.New("STATE_UNTRUSTED")
	}
	f, e := os.Open(s.Path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(info, current) {
		return nil, errors.New("STATE_CHANGED")
	}
	raw, e := io.ReadAll(io.LimitReader(f, int64(s.Limit)+1))
	if e != nil {
		return nil, e
	}
	if len(raw) > s.Limit {
		return nil, errors.New("STATE_TOO_LARGE")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(target); e != nil {
		return nil, e
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("STATE_INVALID")
	}
	return raw, nil
}
func (s Store) Save(value any, previous []byte) ([]byte, error) {
	raw, e := json.Marshal(value)
	if e != nil {
		return nil, e
	}
	if len(raw) > s.Limit {
		return nil, errors.New("STATE_TOO_LARGE")
	}
	dir, e := appmount.Open(filepath.Dir(s.Path), true)
	if e != nil {
		return nil, e
	}
	defer dir.Close()
	var current json.RawMessage
	actual, e := s.Load(&current)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(actual, previous) {
		return nil, errors.New("STATE_CHANGED")
	}
	f, e := os.CreateTemp(filepath.Dir(s.Path), ".storage-state-*")
	if e != nil {
		return nil, e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(raw)
	}
	if e == nil {
		e = f.Sync()
	}
	if e != nil {
		return nil, e
	}
	actual, e = s.Load(&current)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(actual, previous) {
		return nil, errors.New("STATE_CHANGED")
	}
	if e = os.Rename(f.Name(), s.Path); e != nil {
		return nil, e
	}
	if e = dir.Sync(); e != nil {
		return nil, e
	}
	return raw, nil
}

// Remove uses the same trusted directory and byte CAS as Save. The owner must
// hold its host lease and retain its external reservation until completion.
func (s Store) Remove(previous []byte) error {
	if len(previous) == 0 {
		return errors.New("STATE_REMOVE_EXPECTED_REQUIRED")
	}
	var current json.RawMessage
	actual, err := s.Load(&current)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, previous) {
		return errors.New("STATE_CHANGED")
	}
	dir, err := appmount.Open(filepath.Dir(s.Path), false)
	if err != nil {
		return err
	}
	defer dir.Close()
	actual, err = s.Load(&current)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, previous) {
		return errors.New("STATE_CHANGED")
	}
	if err = unix.Unlinkat(int(dir.Fd()), filepath.Base(s.Path), 0); err != nil {
		return err
	}
	return dir.Sync()
}
