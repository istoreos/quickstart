package dockerapp

import (
	"bytes"
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"os"
)

func (n Native) volume() appvolume.Native {
	return appvolume.Native{Reader: n.Reader, Purpose: "docker"}
}
func (n Native) Directory(ctx context.Context, path string) (string, string, uint64, error) {
	return n.volume().Directory(ctx, path)
}
func (n Native) checked(ctx context.Context, b Binding, target bool) (*os.File, uint64, error) {
	return n.volume().Open(ctx, b, target)
}
func (n Native) Check(ctx context.Context, b Binding, empty bool) (*string, error) {
	return n.volume().Check(ctx, b, empty)
}
func (n Native) mountExisting(ctx context.Context, b Binding, persist bool) error {
	return n.volume().MountExisting(ctx, b, persist)
}
func (n Native) Prepare(ctx context.Context, p Parameters) (Binding, error) {
	if err := n.Prerequisites(ctx); err != nil {
		return p.Target, err
	}
	return n.volume().Prepare(ctx, p.Target)
}
func (n Native) PrepareExisting(ctx context.Context, p Parameters) (Binding, error) {
	if err := n.Prerequisites(ctx); err != nil {
		return p.Target, err
	}
	return n.volume().PrepareExisting(ctx, p.Target)
}
func (n Native) Prerequisites(ctx context.Context) error {
	return n.checkInit()
}
func (n Native) CopyPrerequisites(ctx context.Context) error {
	out, err := command(ctx, nil, "/usr/bin/rsync", "--version")
	if err != nil || !bytes.Contains(out, []byte("hardlinks")) || bytes.Contains(out, []byte("no hardlinks")) || !bytes.Contains(out, []byte("ACLs")) || bytes.Contains(out, []byte("no ACLs")) || bytes.Contains(out, []byte("no xattrs")) {
		return errors.New("DOCKER_COPY_CAPABILITY_UNAVAILABLE: 需要支持硬链接、ACL与xattr的rsync")
	}
	return nil
}
