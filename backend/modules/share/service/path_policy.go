package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type PathAccess struct {
	MountPoint string
	ReadOnly   bool
}

type PathPolicy interface {
	Inspect(ctx context.Context, path string) (PathAccess, error)
	Prepare(ctx context.Context, path string, access PathAccess) error
}

type mountPathPolicy struct {
	open       func(string) (io.ReadCloser, error)
	stat       func(string) (os.FileInfo, error)
	eval       func(string) (string, error)
	mkdirAll   func(string, os.FileMode) error
	mountsPath string
}

func NewMountPathPolicy() PathPolicy {
	return &mountPathPolicy{
		open:       func(path string) (io.ReadCloser, error) { return os.Open(path) },
		stat:       os.Stat,
		eval:       filepath.EvalSymlinks,
		mkdirAll:   os.MkdirAll,
		mountsPath: "/proc/self/mountinfo",
	}
}

func (policy *mountPathPolicy) Inspect(_ context.Context, path string) (PathAccess, error) {
	if path == "" || filepath.Clean(path) != path || !strings.HasPrefix(path, "/mnt/") {
		return PathAccess{}, errors.New("share path must be inside a mounted data disk")
	}
	file, err := policy.open(policy.mountsPath)
	if err != nil {
		return PathAccess{}, err
	}
	defer file.Close()

	best := PathAccess{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(strings.SplitN(scanner.Text(), " - ", 2)[0])
		if len(fields) < 6 {
			continue
		}
		mountPoint := decodeMountPath(fields[4])
		if !strings.HasPrefix(mountPoint, "/mnt/") || !pathWithin(path, mountPoint) || len(mountPoint) <= len(best.MountPoint) {
			continue
		}
		best = PathAccess{MountPoint: mountPoint, ReadOnly: optionPresent(fields[5], "ro")}
	}
	if err := scanner.Err(); err != nil {
		return PathAccess{}, err
	}
	if best.MountPoint == "" {
		return PathAccess{}, errors.New("share path is not on a mounted data disk")
	}
	if err := policy.rejectSymlinkEscape(path, best.MountPoint); err != nil {
		return PathAccess{}, err
	}
	return best, nil
}

func (policy *mountPathPolicy) Prepare(_ context.Context, path string, access PathAccess) error {
	if access.ReadOnly {
		info, err := policy.stat(path)
		if err != nil || !info.IsDir() {
			return errors.New("read-only share directory does not exist")
		}
		return nil
	}
	return policy.mkdirAll(path, 0o755)
}

func (policy *mountPathPolicy) rejectSymlinkEscape(path, mountPoint string) error {
	existing := path
	for {
		if _, err := policy.stat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return errors.New("cannot resolve share path")
		}
		existing = parent
	}
	realExisting, err := policy.eval(existing)
	if err != nil {
		return err
	}
	realMount, err := policy.eval(mountPoint)
	if err != nil {
		return err
	}
	if !pathWithin(realExisting, realMount) {
		return errors.New("share path escapes its mounted data disk")
	}
	return nil
}

func pathWithin(path, parent string) bool {
	return path == parent || strings.HasPrefix(path, strings.TrimSuffix(parent, "/")+"/")
}

func optionPresent(options, expected string) bool {
	for _, option := range strings.Split(options, ",") {
		if option == expected {
			return true
		}
	}
	return false
}

func decodeMountPath(value string) string {
	replacer := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return replacer.Replace(value)
}
