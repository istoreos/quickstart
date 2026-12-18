// The native M06 harness changes Docker's single data-root but accepts only
// enrolled task images as destinations. It never formats any disk.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func enrolled(s inventory.Snapshot, id string, seen map[string]bool) bool {
	if seen[id] {
		return false
	}
	seen[id] = true
	defer delete(seen, id)
	r, ok := s.Resource(id)
	if !ok || !r.Identity.Reliable {
		return false
	}
	if r.Kind == "disk" {
		return r.Details["blockType"] == "loop" && strings.HasPrefix(r.Identity.Key, "test-image:")
	}
	if len(r.Parents) == 0 {
		return false
	}
	for _, p := range r.Parents {
		if !enrolled(s, p, seen) {
			return false
		}
	}
	return true
}
func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "root and explicit probe required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/docker-lab-tasks-3d0a")
	native := dockerapp.Native{Reader: reader}
	service := dockerapp.New(reader, tasks, native, dockerapp.Store{Path: dockerapp.StatePath})
	var result any
	var err error
	switch os.Args[1] {
	case "ack-interrupted":
		var history []execution.Task
		history, err = tasks.List()
		if err == nil {
			for _, task := range history {
				if task.State == "interrupted" || task.State == "running" || task.State == "queued" {
					result, err = tasks.Reconcile(ctx, task.ID, true, true)
					if err != nil {
						break
					}
				}
			}
		}
	case "prepare-metadata", "verify-metadata":
		result, err = metadata(ctx, reader, native, os.Args[1] == "prepare-metadata")
	case "restore-boot-loops":
		result, err = restoreLoops(ctx)
	case "boot-inject":
		result, err = bootInject(ctx, reader)
	case "delayed-attach":
		result, err = delayedAttach(ctx, reader)
	case "reset-fixture":
		result, err = resetFixture(ctx, native)
	case "space-change":
		result, err = spaceChange(ctx, reader, tasks)
	case "fault-sequence":
		result, err = faultSequence(ctx, reader, tasks)
	case "verify-space-change":
		result, err = verifySpaceChange(ctx, reader, tasks)
	case "inspect":
		result = map[string]any{"scope": "production Docker provider; enrolled targets only; no writes", "status": service.Status(ctx), "inventory": reader.Snapshot(ctx, true)}
	case "serve":
		err = serve(reader, tasks, service)
	case "migrate-files", "migrate-volume", "migrate-scoped", "migrate-volume-second", "migrate-verified4k", "migrate-volume-final", "resume":
		s := reader.Snapshot(ctx, true)
		draft := dockerapp.Draft{Kind: "migrate"}
		if os.Args[1] == "resume" {
			draft.Kind = "resume"
		} else {
			for _, r := range s.Resources {
				if r.Kind != "filesystem" || !enrolled(s, r.ID, map[string]bool{}) {
					continue
				}
				if os.Args[1] == "migrate-files" && strings.Contains(strings.Join(r.Mounts, "|"), "/mnt/m05-3d0a-purpose-layout-512") {
					draft.ResourceID = r.ID
					draft.MountPoint = "/mnt/m05-3d0a-purpose-layout-512"
				}
				if os.Args[1] == "migrate-verified4k" && strings.Contains(strings.Join(r.Mounts, "|"), "/mnt/m05-3d0a-purpose-layout-verified-4k") {
					draft.ResourceID = r.ID
					draft.MountPoint = "/mnt/m05-3d0a-purpose-layout-verified-4k"
					draft.Path = draft.MountPoint + "/docker cold-copy"
				}
				if os.Args[1] == "migrate-scoped" && strings.Contains(strings.Join(r.Mounts, "|"), "/mnt/m05-3d0a-purpose-scoped-512") {
					draft.ResourceID = r.ID
					draft.MountPoint = "/mnt/m05-3d0a-purpose-scoped-512"
					draft.Path = draft.MountPoint + "/docker O'" + "Brien $literal"
				}
				if strings.HasPrefix(os.Args[1], "migrate-volume") && r.Identity.UUID == "e9be945c-7a07-47d0-a1d5-b05d71f3161d" {
					draft.ResourceID = r.ID
					draft.MountPoint = "/mnt/quickstart-docker-" + r.Identity.UUID
					draft.Path = draft.MountPoint + "/docker O'Brien $literal"
					if os.Args[1] == "migrate-volume-second" {
						draft.Path = draft.MountPoint + "/docker verified O'Brien $literal"
					}
					if os.Args[1] == "migrate-volume-final" {
						draft.Path = draft.MountPoint + "/docker final O'Brien $literal"
					}
				}
			}
			if draft.ResourceID == "" {
				err = errors.New("fixed enrolled target missing")
				break
			}
		}
		var preview dockerapp.Preview
		preview, err = service.Preflight(ctx, draft, true)
		if err != nil {
			result = map[string]any{"draft": draft, "status": service.Status(ctx)}
			break
		}
		var job execution.Task
		job, err = service.Apply(ctx, preview.Plan, "m06-3d0a-"+os.Args[1]+"-"+fmt.Sprint(time.Now().UnixNano()), preview.Confirmation, true, true)
		if err != nil {
			result = map[string]any{"preview": preview}
			break
		}
		for {
			job, err = tasks.Get(job.ID)
			if err != nil || job.State != "queued" && job.State != "running" {
				break
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
			if err != nil {
				break
			}
		}
		result = map[string]any{"scope": "real signed production handoff; no filesystem formatting; source retained", "preview": preview, "task": job, "status": service.Status(ctx)}
		if err == nil && job.State != "succeeded" {
			err = errors.New("Docker task did not succeed")
		}
	default:
		err = errors.New("unknown fixed probe")
	}
	output := map[string]any{"result": result, "error": ""}
	if err != nil {
		output["error"] = err.Error()
	}
	json.NewEncoder(os.Stdout).Encode(output)
	if err != nil {
		os.Exit(1)
	}
}
