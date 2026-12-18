package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/service"
	"github.com/istoreos/quickstart/backend/utils"
)

func facadeFaultProbe(ctx context.Context, kind string) (map[string]any, error) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-m04-config-fault-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tool, condition, marker := "", "", ""
	switch kind {
	case "scan":
		tool = "mdadm"
		condition = `[ "$1" = -Ds ]`
		marker = "mdadm -Ds"
	case "invalid-scan":
		tool = "mdadm"
		condition = `[ "$1" = -Ds ]`
		marker = "UUID"
	case "pending":
		tool = "uci"
		condition = `[ "$1" = -q ] && [ "$2" = changes ] && [ "$3" = mdadm ]`
		marker = "未提交"
	case "enable":
		tool = "ln"
		condition = `[ "$3" = /etc/rc.d/S10mdadm ]`
		marker = "开机启用"
	default:
		return nil, errors.New("unknown fault")
	}
	actualTool, err := exec.LookPath(tool)
	if err != nil {
		return nil, err
	}
	script := "#!/bin/sh\nif " + condition + "; then echo injected-" + kind + "-failure >&2; exit 76; fi\nexec " + utils.ShellQuote(actualTool) + " \"$@\"\n"
	if kind == "invalid-scan" {
		script = "#!/bin/sh\nif " + condition + "; then printf '%s\\n' 'ARRAY /dev/md1 UUID=invalid'; exit 0; fi\nexec " + utils.ShellQuote(actualTool) + " \"$@\"\n"
	}
	if err = os.WriteFile(filepath.Join(dir, tool), []byte(script), 0700); err != nil {
		return nil, err
	}
	startLink := "/etc/rc.d/S10mdadm"
	originalLink := ""
	restoreLink := func() error {
		if originalLink == "" {
			return nil
		}
		if target, err := os.Readlink(startLink); err == nil {
			if target != originalLink {
				return errors.New("start link changed unexpectedly")
			}
			return nil
		}
		return os.Symlink(originalLink, startLink)
	}
	if kind == "enable" {
		originalLink, err = os.Readlink(startLink)
		if err != nil || originalLink != "../init.d/mdadm" {
			return nil, errors.New("unexpected original mdadm start link")
		}
		if err = os.Remove(startLink); err != nil {
			return nil, err
		}
		defer restoreLink()
	}
	beforeHash, err := configHash()
	if err != nil {
		return nil, err
	}
	oldPath := os.Getenv("PATH")
	if err = os.Setenv("PATH", dir+":"+oldPath); err != nil {
		return nil, err
	}
	defer os.Setenv("PATH", oldPath)
	failedResult, callErr := facadeProbe(ctx, false, "raid1", false)
	if err = os.Setenv("PATH", oldPath); err != nil {
		return failedResult, err
	}
	if err = restoreLink(); err != nil {
		return failedResult, err
	}
	if callErr == nil || failedResult == nil {
		return failedResult, errors.New("fault was not reported")
	}
	failedTask, ok := failedResult["createTask"].(execution.Task)
	if !ok || failedTask.State != "failed" {
		return failedResult, errors.New("fault lost failed task")
	}
	matched := false
	for _, step := range failedTask.Steps {
		if strings.Contains(step.Name, "格式化") {
			return failedResult, errors.New("filesystem formatting continued after configuration failure")
		}
		if strings.Contains(step.Error, marker) {
			matched = true
		}
	}
	if !matched {
		return failedResult, fmt.Errorf("wrong failure stage: %v", callErr)
	}
	afterFailureHash, err := configHash()
	if err != nil {
		return failedResult, err
	}
	if kind != "enable" && afterFailureHash != beforeHash {
		return failedResult, errors.New("configuration changed before successful discovery/transaction")
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	var array inventory.Resource
	members := []string{}
	for _, r := range snapshot.Resources {
		if r.Kind != "md" || !r.Identity.Reliable {
			continue
		}
		if array.ID != "" || r.Filesystem != "" || len(r.Parents) != 2 || len(r.Mounts) != 0 {
			return failedResult, errors.New("unexpected active array during fault cleanup")
		}
		seen := map[string]bool{}
		for _, id := range r.Parents {
			part, ok := snapshot.Resource(id)
			if !ok || len(part.Parents) != 1 {
				return failedResult, errors.New("fault cleanup member missing")
			}
			parent, ok := snapshot.Resource(part.Parents[0])
			if !ok {
				return failedResult, errors.New("fault cleanup parent missing")
			}
			raw, err := os.ReadFile("/sys/class/block/" + filepath.Base(parent.CurrentPath) + "/loop/backing_file")
			if err != nil {
				return failedResult, err
			}
			image := strings.TrimSpace(string(raw))
			if image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-0.img") && image != filepath.Join(labsource.BaseDir, "m04-3d0a-members-1.img") {
				return failedResult, errors.New("fault cleanup selected another source")
			}
			key, err := labsource.Verify(filepath.Base(parent.CurrentPath))
			if err != nil || key != parent.Identity.Key || seen[image] {
				return failedResult, errors.New("fault cleanup identity mismatch")
			}
			seen[image] = true
			members = append(members, part.CurrentPath)
		}
		array = r
	}
	if array.ID == "" {
		return failedResult, errors.New("native create did not finish before injected fault")
	}
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	targets := []probeTarget{{array.CurrentPath, "array"}}
	for _, member := range members {
		targets = append(targets, probeTarget{member, "array"})
	}
	body := map[string]any{"path": array.CurrentPath, "members": members}
	cleanup, err := runApprovedProbe(ctx, reader, manager, "raid/delete", body, targets, []string{"raid"}, nil, func(taskCtx context.Context) error {
		raw, _ := json.Marshal(body)
		_, err := service.RaidPostDelete(taskCtx, httptest.NewRequest("POST", "/raid/delete/", bytes.NewReader(raw)))
		return err
	})
	if err != nil {
		return map[string]any{"failedCreate": failedTask, "cleanup": cleanup}, err
	}
	finalHash, err := configHash()
	if err != nil || finalHash != beforeHash {
		return failedResult, errors.New("cleanup failed to preserve unrelated saved configuration")
	}
	return map[string]any{"status": "passed", "fault": kind, "scope": "real production Create with native RAID creation; isolated failing tool only at specified config stage; no filesystem formatting after failure; explicit later production Delete cleanup", "failedCreate": failedTask, "arrayBeforeCleanup": array, "cleanup": cleanup, "configHashBefore": beforeHash, "configHashAfterFailure": afterFailureHash, "configHashAfterCleanup": finalHash}, nil
}
