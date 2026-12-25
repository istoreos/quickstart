package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

func viewFaultProbe(ctx context.Context, mode string) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	var filesystem string
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "filesystem" && r.Identity.UUID == "937f5bb8-9827-4809-ba8f-17a605c73175" {
			filesystem = r.ID
		}
	}
	if filesystem == "" {
		return nil, errors.New("M07 workspace filesystem missing")
	}
	workspace, _, err := recovery.BindDirectory(ctx, reader, filesystem, faultWorkspace)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(workspace.Path, ".quickstart-recovery-views")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return map[string]any{"records": []recovery.ViewRecord{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var records []recovery.ViewRecord
	var paths []string
	for _, entry := range entries {
		if !regexp.MustCompile(`^[a-f0-9]{32}\.json$`).MatchString(entry.Name()) {
			continue
		}
		var record recovery.ViewRecord
		if _, err = (statefile.Store{Path: filepath.Join(root, entry.Name()), Limit: 64 * 1024}).Load(&record); err != nil {
			return nil, err
		}
		if record.ID != strings.TrimSuffix(entry.Name(), ".json") || record.Source.Owner != "system" || record.Source.ID != systemFixtureID || record.Point.ID != "5141ee41aa0acafb1515f42e95f0c574" {
			return nil, errors.New("unexpected view in this exclusive fault workspace")
		}
		records = append(records, record)
		paths = append(paths, filepath.Join(root, record.ID))
	}
	if records == nil {
		records = []recovery.ViewRecord{}
	}
	if mode == "fault-view-invalidate" {
		if len(records) != 1 || records[0].State != "ready" {
			return nil, errors.New("expected one ready view to inject fault")
		}
		driver := recovery.SystemViews{Points: recovery.SystemPoints{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}}, Workspace: workspace}
		if err = driver.Guard(ctx); err != nil {
			return nil, err
		}
		directory, err := driver.Directory(paths[0], records[0])
		if err != nil {
			return nil, err
		}
		if err = unix.Unmount(directory, 0); err != nil {
			return nil, err
		}
		return map[string]any{"status": "own-read-only-view-invalidated", "view": records[0].ID, "point": records[0].Point.ID}, nil
	}
	return map[string]any{"records": records}, nil
}
