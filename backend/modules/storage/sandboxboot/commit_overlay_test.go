package sandboxboot

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func commitOriginFixture() []byte {
	v := make([]byte, 29)
	v[0] = 0
	v[1] = 0xfb
	v[2] = 29
	v[4] = 1
	return v
}

func TestCommitNormalizesOnlyQualifiedOverlayIdentityAndKeepsOriginalTopIdentity(t *testing.T) {
	f := commitTrees(t)
	commitFile(t, f.basePath, "etc/config/value", "old")
	commitFile(t, f.rootPath, "etc/config/value", "new")
	for _, item := range []struct {
		path, key string
		value     []byte
	}{
		{f.basePath, "uuid", bytes.Repeat([]byte{1}, 16)},
		{f.rootPath, "uuid", bytes.Repeat([]byte{2}, 16)},
		{filepath.Join(f.basePath, "etc"), "impure", []byte("y")},
		{filepath.Join(f.rootPath, "etc"), "impure", []byte("y")},
		{filepath.Join(f.basePath, "etc"), "origin", commitOriginFixture()},
		{filepath.Join(f.rootPath, "etc"), "origin", commitOriginFixture()},
		{filepath.Join(f.rootPath, "etc/config/value"), "origin", commitOriginFixture()},
	} {
		if e := unix.Setxattr(item.path, "user.overlay."+item.key, item.value, 0); e != nil {
			t.Fatal(e)
		}
	}
	if e := unix.Setxattr(filepath.Join(f.rootPath, "etc/config/value"), "user.fixture", []byte("preserved"), 0); e != nil {
		t.Fatal(e)
	}
	plan, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage))
	if e != nil {
		t.Fatal(e)
	}
	for _, relative := range []string{"", "etc", "etc/config/value"} {
		dir, e := commitOpen(f.stage, "")
		if e != nil {
			t.Fatal(e)
		}
		if relative != "" {
			dir.Close()
			dir, e = commitOpen(f.stage, "etc")
			if e != nil {
				t.Fatal(e)
			}
		}
		name := ""
		if relative == "etc/config/value" {
			dir.Close()
			dir, e = commitOpen(f.stage, "etc/config")
			name = "value"
			if e != nil {
				t.Fatal(e)
			}
		}
		attrs, e := commitAttrs(int(dir.Fd()), name)
		dir.Close()
		if e != nil {
			t.Fatal(e)
		}
		for key := range attrs {
			if key == "user.overlay.uuid" || key == "user.overlay.origin" || key == "user.overlay.impure" {
				t.Fatal("transplanted stale identity", key)
			}
		}
		if relative == "etc/config/value" && string(attrs["user.fixture"]) != "preserved" {
			t.Fatal("lost ordinary file xattr")
		}
	}
	before, _ := commitAttrs(int(f.base.Fd()), "")
	_, e = installCommitTree(context.Background(), f.base, f.stage, plan, "user.overlay.", commitInstallHooks{Check: func(context.Context) error { return nil }, Phase: func(string, commitInstallProof) error { return nil }, Sync: func() error { return unix.Syncfs(int(f.base.Fd())) }})
	if e != nil {
		t.Fatal(e)
	}
	after, _ := commitAttrs(int(f.base.Fd()), "")
	if !bytes.Equal(before["user.overlay.uuid"], after["user.overlay.uuid"]) {
		t.Fatal("replaced actual base overlay UUID")
	}
	if commitRead(t, f.basePath, "etc/config/value") != "new" || commitRead(t, f.rootPath, "etc/config/value") != "new" {
		t.Fatal("content changed or original cleared")
	}
}

func TestCommitUnknownOrSemanticOverlayAttributesStayClosed(t *testing.T) {
	for _, mode := range []string{"redirect", "metacopy", "whiteout", "upper", "nlink", "protattr", "future", "impure-invalid", "uuid-child", "origin-version", "origin-magic", "origin-length", "origin-flags", "origin-upper", "origin-type"} {
		t.Run(mode, func(t *testing.T) {
			f := commitTrees(t)
			commitFile(t, f.rootPath, "data", "payload")
			path, key, value := f.rootPath, mode, []byte("y")
			switch mode {
			case "impure-invalid":
				key = "impure"
				value = []byte("n")
			case "uuid-child":
				key = "uuid"
				path = filepath.Join(f.rootPath, "data")
				value = make([]byte, 16)
			case "origin-version", "origin-magic", "origin-length", "origin-flags", "origin-upper", "origin-type":
				key = "origin"
				value = commitOriginFixture()
				switch mode {
				case "origin-version":
					value[0] = 1
				case "origin-magic":
					value[1] = 0
				case "origin-length":
					value[2] = 28
				case "origin-flags":
					value[3] = 8
				case "origin-upper":
					value[3] = 2
				case "origin-type":
					value[4] = 2
				}
			}
			if e := unix.Setxattr(path, "user.overlay."+key, value, 0); e != nil {
				t.Fatal(e)
			}
			if _, e := stageCommitTree(context.Background(), f.base, f.root, f.stage, "user.overlay.", commitStageTestHooks(f.stage)); e == nil {
				t.Fatal("unknown feature accepted", mode)
			}
			entries, e := os.ReadDir(f.stagePath)
			if e != nil || len(entries) != 0 {
				t.Fatal("rejection wrote stage", e)
			}
		})
	}
}
