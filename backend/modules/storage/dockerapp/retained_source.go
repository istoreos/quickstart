package dockerapp

import (
	"context"
	"path/filepath"
	"strings"
)

// RetainedBaseSource is a read-only explanation of a completed handoff, never
// cleanup authority. An old registration or directory name alone proves none.
func (n Native) RetainedBaseSource(ctx context.Context, baseUUID string) (string, bool) {
	state, raw, err := (Store{Path: StatePath}).Load()
	if err != nil || len(raw) == 0 {
		return "", false
	}
	cfg, err := n.Configuration(ctx)
	if err != nil {
		return "", false
	}
	return retainedBaseSource(ctx, state, cfg, baseUUID, n.Directory)
}

func retainedBaseSource(ctx context.Context, state State, cfg Runtime, baseUUID string, inspect func(context.Context, string) (string, string, uint64, error)) (string, bool) {
	source := state.Parameters.Source
	if state.Phase != "active" || baseUUID == "" || source.UUID != baseUUID || source.Inode == 0 || !strings.HasPrefix(source.Path, "/overlay/upper/") || filepath.Clean(source.Path) != source.Path || !baseSourceView(source.Path, source.MountPoint, source.MountRoot) || state.Parameters.Target.Path == source.Path || configurationMatches(state, cfg) != nil {
		return "", false
	}
	mount, root, inode, err := inspect(ctx, source.Path)
	if err != nil || !baseSourceView(source.Path, mount, root) || inode != source.Inode {
		return "", false
	}
	return source.Path, true
}

// Native Docker binds its own root while running and removes that bind on
// stop. Both views must identify the same location in the verified base tree.
func baseSourceView(source, mount, root string) bool {
	return mount == "/overlay" && root == "/" || mount == source && root == strings.TrimPrefix(source, "/overlay")
}
