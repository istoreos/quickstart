package dockerapp

import (
	"context"
	"errors"
	"testing"
)

func TestRetainedBaseSourceRequiresActiveConfigurationAndActualDirectoryIdentity(t *testing.T) {
	s := State{Phase: "active", ConfiguredDigest: "current-config", Parameters: Parameters{Source: Binding{UUID: "base-fs", Inode: 41, MountPoint: "/overlay", MountRoot: "/", Path: "/overlay/upper/opt/docker"}, Target: Binding{Path: "/mnt/data/docker"}}}
	cfg := Runtime{Path: "/mnt/data/docker", ConfigDigest: "current-config"}
	inspect := func(context.Context, string) (string, string, uint64, error) { return "/overlay", "/", 41, nil }
	if p, ok := retainedBaseSource(context.Background(), s, cfg, "base-fs", inspect); !ok || p != s.Parameters.Source.Path {
		t.Fatal("verified original source missing")
	}
	for _, edit := range []func(*State){func(s *State) { s.Phase = "copying" }, func(s *State) { s.ConfiguredDigest = "" }, func(s *State) { s.Parameters.Source.UUID = "other" }, func(s *State) { s.Parameters.Source.Inode = 0 }, func(s *State) { s.Parameters.Source.Path = "/overlay/upper/../docker" }, func(s *State) { s.Parameters.Source.MountRoot = "/upper" }} {
		v := s
		edit(&v)
		called := false
		if _, ok := retainedBaseSource(context.Background(), v, cfg, "base-fs", func(context.Context, string) (string, string, uint64, error) {
			called = true
			return inspect(context.Background(), "")
		}); ok || called {
			t.Fatal("unverified record became source explanation")
		}
	}
	for _, changed := range []Runtime{{Path: "/mnt/other/docker", ConfigDigest: cfg.ConfigDigest}, {Path: cfg.Path, ConfigDigest: "changed"}} {
		if _, ok := retainedBaseSource(context.Background(), s, changed, "base-fs", inspect); ok {
			t.Fatal("external configuration accepted")
		}
	}
	for _, read := range []func(context.Context, string) (string, string, uint64, error){func(context.Context, string) (string, string, uint64, error) { return "/overlay", "/", 42, nil }, func(context.Context, string) (string, string, uint64, error) { return "/other", "/", 41, nil }, func(context.Context, string) (string, string, uint64, error) { return "", "", 0, errors.New("unknown") }} {
		if _, ok := retainedBaseSource(context.Background(), s, cfg, "base-fs", read); ok {
			t.Fatal("unverified actual directory accepted")
		}
	}
}

func TestRetainedBaseSourceAllowsOnlyEquivalentNativeBindViews(t *testing.T) {
	for _, recordedBind := range []bool{false, true} {
		for _, currentBind := range []bool{false, true} {
			source := Binding{UUID: "base-fs", Inode: 41, MountPoint: "/overlay", MountRoot: "/", Path: "/overlay/upper/opt/docker"}
			if recordedBind {
				source.MountPoint = source.Path
				source.MountRoot = "/upper/opt/docker"
			}
			state := State{Phase: "active", ConfiguredDigest: "config", Parameters: Parameters{Source: source, Target: Binding{Path: "/mnt/data/docker"}}}
			mount, root := "/overlay", "/"
			if currentBind {
				mount, root = source.Path, "/upper/opt/docker"
			}
			if _, ok := retainedBaseSource(context.Background(), state, Runtime{Path: "/mnt/data/docker", ConfigDigest: "config"}, "base-fs", func(context.Context, string) (string, string, uint64, error) { return mount, root, 41, nil }); !ok {
				t.Fatal("equivalent base directory view rejected")
			}
		}
	}
	for _, view := range [][2]string{{"/overlay/upper/opt/docker", "/upper/other"}, {"/other", "/upper/opt/docker"}, {"/overlay", "/upper"}} {
		if baseSourceView("/overlay/upper/opt/docker", view[0], view[1]) {
			t.Fatal("different location accepted")
		}
	}
}
