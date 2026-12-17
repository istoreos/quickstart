package execution

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

var idPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (m *Manager) lock() (*os.File, error) {
	// The configured directory is on the protected system filesystem, never on
	// the managed data volume. Reject symlinks at every existing path component.
	path := filepath.Clean(m.dir)
	if !filepath.IsAbs(path) {
		return nil, errors.New("journal requires an absolute protected path")
	}
	for parent := path; parent != "/"; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
			return nil, errors.New("unsafe journal path")
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	fd, err := syscall.Open(filepath.Join(path, "writer.lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "writer.lock")
	if err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, ErrBusy
	}
	return file, nil
}
func unlock(file *os.File) { syscall.Flock(int(file.Fd()), syscall.LOCK_UN); file.Close() }
func (m *Manager) read(id string) (Task, error) {
	if !idPattern.MatchString(id) {
		return Task{}, errors.New("invalid task ID")
	}
	fd, err := syscall.Open(filepath.Join(m.dir, id+".json"), syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return Task{}, &os.PathError{Op: "open task", Path: id, Err: err}
	}
	file := os.NewFile(uintptr(fd), id)
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, recordLimit+1))
	if err != nil {
		return Task{}, err
	}
	if len(raw) > recordLimit {
		return Task{}, errors.New("task record too large")
	}
	var task Task
	if err = json.Unmarshal(raw, &task); err != nil {
		return Task{}, err
	}
	if task.ID != id || task.State == "" || task.Digest == "" {
		return Task{}, errors.New("damaged task record")
	}
	return task, nil
}
func (m *Manager) save(task Task) error {
	raw, err := json.Marshal(task)
	if err != nil {
		return err
	}
	if len(raw) > recordLimit {
		return errors.New("task record too large")
	}
	temp, err := os.CreateTemp(m.dir, ".intent-*")
	if err != nil {
		return err
	}
	path := temp.Name()
	defer os.Remove(path)
	if _, err = temp.Write(raw); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if err = os.Rename(path, filepath.Join(m.dir, task.ID+".json")); err != nil {
		return err
	}
	dir, err := os.Open(m.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func (m *Manager) list() ([]Task, error) {
	entries, err := os.ReadDir(m.dir)
	if os.IsNotExist(err) {
		return []Task{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(entries) > 2*m.maxRecords+16 {
		return nil, errors.New("journal directory limit exceeded")
	}
	tasks := []Task{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		task, err := m.read(id)
		if err != nil {
			return nil, fmt.Errorf("journal record unavailable: %w", err)
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	return tasks, nil
}
