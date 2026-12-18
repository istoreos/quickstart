package service

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

type pathTestInfo struct{ directory bool }

func (info pathTestInfo) Name() string       { return "data" }
func (info pathTestInfo) Size() int64        { return 0 }
func (info pathTestInfo) Mode() os.FileMode  { return os.ModeDir }
func (info pathTestInfo) ModTime() time.Time { return time.Time{} }
func (info pathTestInfo) IsDir() bool        { return info.directory }
func (info pathTestInfo) Sys() any           { return nil }

func syntheticMountPolicy(mountinfo string) *mountPathPolicy {
	return &mountPathPolicy{
		open:       func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(mountinfo)), nil },
		stat:       func(string) (os.FileInfo, error) { return pathTestInfo{directory: true}, nil },
		eval:       func(path string) (string, error) { return path, nil },
		mkdirAll:   func(string, os.FileMode) error { return nil },
		mountsPath: "synthetic",
	}
}

func TestMountPathPolicyAcceptsMountedDataPathAndReportsReadOnly(t *testing.T) {
	policy := syntheticMountPolicy("31 20 8:1 / /mnt/data ro,relatime - ext4 /dev/sda1 rw\n")
	access, err := policy.Inspect(context.Background(), "/mnt/data/photos")
	if err != nil {
		t.Fatalf("Inspect returned error: %v", err)
	}
	if access.MountPoint != "/mnt/data" || !access.ReadOnly {
		t.Fatalf("access = %#v", access)
	}
}

func TestMountPathPolicyRejectsUnsafeOrUnmountedPaths(t *testing.T) {
	policy := syntheticMountPolicy("31 20 8:1 / /mnt/data rw,relatime - ext4 /dev/sda1 rw\n")
	for _, path := range []string{"/etc", "/mnt/data/../other", "/mnt/unmounted/files"} {
		if _, err := policy.Inspect(context.Background(), path); err == nil {
			t.Fatalf("unsafe path accepted: %q", path)
		}
	}
}

type fixedPathPolicy struct {
	access   PathAccess
	inspect  error
	prepared bool
}

func (policy *fixedPathPolicy) Inspect(context.Context, string) (PathAccess, error) {
	return policy.access, policy.inspect
}
func (policy *fixedPathPolicy) Prepare(context.Context, string, PathAccess) error {
	policy.prepared = true
	return nil
}

func TestReadOnlyPathRejectsWritePermissionAndAllowsReadOnly(t *testing.T) {
	policy := &fixedPathPolicy{access: PathAccess{MountPoint: "/mnt/data", ReadOnly: true}}
	svc := NewServiceWithPathPolicy(&fakeStore{}, policy)
	input := CreateInput{Name: "photos", Path: "/mnt/data/photos", Samba: true, Users: []*models.ShareServiceUserPermission{{UserName: "alice", Rw: true}}}
	if err := svc.Create(context.Background(), input); err == nil || err.Error() != "read-only share path cannot grant write access" {
		t.Fatalf("write access error = %v", err)
	}
	input.Users[0].Rw, input.Users[0].Ro = false, true
	if err := svc.Create(context.Background(), input); err != nil {
		t.Fatalf("read-only access rejected: %v", err)
	}
	if !policy.prepared {
		t.Fatal("path was not prepared")
	}
}
