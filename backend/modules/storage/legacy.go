package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/raid/writecommands"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// LegacyWrites preserves the old request/response protocol. The storage task
// owns the operation, while clients may optionally provide an idempotency key.
// New write routes use the same manager and guard, with explicit preflight.
func LegacyWrites(next http.Handler, reader Reader, manager *execution.Manager) http.Handler {
	return LegacyWritesWithRaidConfirmations(next, reader, manager, nil)
}
func LegacyWritesWithRaidConfirmations(next http.Handler, reader Reader, manager *execution.Manager, confirmations *RaidConfirmations) http.Handler {
	return legacyWritesWithMask(next, reader, manager, confirmations, hotplug.Native{})
}

func legacyWritesWithMask(next http.Handler, reader Reader, manager *execution.Manager, confirmations *RaidConfirmations, mask hotplug.Coordinator) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := legacyAction(r.Method, r.URL.Path)
		if action == "" {
			next.ServeHTTP(w, r)
			return
		}
		if action == "guide/docker/transfer" {
			httpapi.RespondError(errors.New("DOCKER_MIGRATION_PLAN_REQUIRED: 请使用Docker存储迁移计划；旧运行中复制和直接切换目录入口已停用"), w)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024+1))
		if err != nil || len(body) > 1024*1024 {
			httpapi.RespondError(errors.New("INVALID_REQUEST"), w)
			return
		}
		if len(bytes.TrimSpace(body)) == 0 {
			body = []byte(`{}`)
		}
		if action == "quickstart/set" || action == "quickstart/delete" {
			var config struct {
				Key string `json:"key"`
			}
			if err := json.Unmarshal(body, &config); err != nil {
				httpapi.RespondError(err, w)
				return
			}
			if !writeguard.IsStorageConfigKey(config.Key) {
				r.Body = io.NopCloser(bytes.NewReader(body))
				next.ServeHTTP(w, r)
				return
			}
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			var nonce [16]byte
			if _, err = rand.Read(nonce[:]); err != nil {
				httpapi.RespondError(err, w)
				return
			}
			key = hex.EncodeToString(nonce[:])
		}
		var task execution.Task
		if prior, lookupErr := manager.LookupKey(key); lookupErr == nil {
			digest := sha256.Sum256(body)
			var priorParams map[string]string
			_ = json.Unmarshal(prior.Plan.Request.Parameters, &priorParams)
			if prior.Plan.Request.Action != action || priorParams["requestDigest"] != hex.EncodeToString(digest[:]) {
				httpapi.RespondError(errors.New("IDEMPOTENCY_CONFLICT"), w)
				return
			}
			task = prior
		} else if !os.IsNotExist(lookupErr) {
			httpapi.RespondError(lookupErr, w)
			return
		}
		if task.ID == "" {
			allowed := inventory.ForRequest(r.Context(), inventory.Snapshot{}).Has("authorization")
			var plan execution.Plan
			if ticket := r.Header.Get(RaidConfirmationHeader); ticket != "" {
				if confirmations == nil || !raidWriteAction(action) {
					httpapi.RespondError(errors.New("CONFIRMATION_UNAVAILABLE"), w)
					return
				}
				plan, err = confirmations.lookup(ticket, action, body)
			} else {
				plan, err = manager.PreflightBuild(r.Context(), allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
					return legacyRequest(action, body, snapshot)
				})
			}
			if err != nil {
				httpapi.RespondError(err, w)
				return
			}

			var response []byte
			step := execution.Step{Name: action, Run: func(ctx context.Context) error {
				run := func(ctx context.Context) error {
					// Rebuild the body for the original handler. Context is owned by the task.
					ctx = approved.With(ctx, plan.Request, plan.Check, reader)
					var confirmed map[string]string
					_ = json.Unmarshal(plan.Request.Parameters, &confirmed)
					if member := confirmed["existingRaidMember"]; member != "" {
						ctx = lease.WithExistingRaidMember(ctx, member)
					}
					req := r.Clone(inventory.WithWriteAccess(ctx, allowed))
					req.Body = io.NopCloser(bytes.NewReader(body))
					recorder := &legacyResponse{header: http.Header{}}
					next.ServeHTTP(recorder, req)
					response = append([]byte(nil), recorder.body.Bytes()...)
					var envelope struct {
						Success int    `json:"success"`
						Error   string `json:"error"`
					}
					if recorder.overflow || (recorder.code != 0 && recorder.code != http.StatusOK) || json.Unmarshal(response, &envelope) != nil {
						return errors.New("旧入口未返回可验证的结果")
					}
					if envelope.Success != 0 {
						return errors.New(envelope.Error)
					}
					return nil
				}
				if !legacyNeedsHotplugMask(action) {
					return run(ctx)
				}
				parents, err := legacyMaskParents(reader.Snapshot(ctx, true), plan.Request)
				if err != nil {
					return err
				}
				return hotplug.RunMaskedParents(ctx, mask, parents, run)
			}, Response: func() json.RawMessage { return response }}
			task, err = manager.Submit(r.Context(), plan, key, allowed, []execution.Step{step, manager.VerificationStep(plan.Check)})
			if err != nil {
				httpapi.RespondError(err, w)
				return
			}
		}
		w.Header().Set("X-Storage-Task-ID", task.ID)
		timer := time.NewTicker(100 * time.Millisecond)
		defer timer.Stop()
		for {
			if task.State != "queued" && task.State != "running" {
				if len(task.Response) > 0 && replayableResponse(task) {
					w.Header().Set("Content-Type", "application/json")
					w.Write(task.Response)
				} else {
					httpapi.RespondError(errors.New(task.Error), w)
				}
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-timer.C:
			}
			task, err = manager.Get(task.ID)
			if err != nil {
				httpapi.RespondError(err, w)
				return
			}
		}
	})
}

func legacyNeedsHotplugMask(action string) bool {
	switch action {
	case "nas/disk/init", "nas/disk/partition/format", "nas/sandbox", "raid/create", "raid/add", "raid/recover", "raid/remove":
		return true
	default:
		return false
	}
}

// Fence every signed target through live inventory, never the old handler's
// untrusted JSON path. Multiple RAID members share one mask lifetime.
func legacyMaskParents(s inventory.Snapshot, request writeguard.Request) ([]string, error) {
	if len(request.Targets) == 0 {
		return nil, errors.New("HOTPLUG_MASK_TARGET_REQUIRED")
	}
	parents := make([]string, 0, len(request.Targets))
	seen := make(map[string]bool, len(request.Targets))
	for _, target := range request.Targets {
		r, ok := s.Resource(target.ID)
		if !ok {
			return nil, errors.New("HOTPLUG_MASK_TARGET_CHANGED")
		}
		if r.Kind == "partition" && len(r.Parents) == 1 {
			r, ok = s.Resource(r.Parents[0])
		}
		if !ok || r.Kind != "disk" && r.Kind != "md" || !strings.HasPrefix(r.CurrentPath, "/dev/") {
			return nil, errors.New("HOTPLUG_MASK_PARENT_UNVERIFIED")
		}
		parent := filepath.Base(r.CurrentPath)
		if !seen[parent] {
			seen[parent] = true
			parents = append(parents, parent)
		}
	}
	return parents, nil
}
func legacyAction(method, path string) string {
	if method != http.MethodPost {
		return ""
	}
	path = strings.TrimPrefix(path, "/cgi-bin/luci/istore/")
	path = strings.TrimPrefix(path, "u/")
	switch strings.TrimSuffix(path, "/") {
	case "nas/disk/init", "nas/disk/initrest", "nas/disk/partition/format", "nas/disk/partition/mount",
		"nas/sandbox", "nas/sandbox/commit", "nas/sandbox/reset", "nas/sandbox/exit",
		"raid/create", "raid/add", "raid/remove", "raid/recover", "raid/delete", "raid/autofix",
		"smart/config", "smart/test", "guide/docker/transfer", "guide/docker/switch",
		"guide/aria2/init", "guide/qbittorrent/init", "guide/transmission/init", "guide/global-folders", "quickstart/set", "quickstart/delete":
		return strings.TrimSuffix(path, "/")
	}
	return ""
}
func legacyRequest(action string, body []byte, s inventory.Snapshot) (writeguard.Request, error) {
	var input struct {
		Level              string   `json:"level"`
		CheckRaidPartition bool     `json:"checkRaidPartition"`
		ConfigKey          string   `json:"key"`
		MountPath          string   `json:"mountPath"`
		MountPoint         string   `json:"mountPoint"`
		Name               string   `json:"name"`
		Path               string   `json:"path"`
		MemberPath         string   `json:"memberPath"`
		DevicePath         string   `json:"devicePath"`
		DevicePaths        []string `json:"devicePaths"`
		Members            []string `json:"members"`
		ConfigPath         string   `json:"configPath"`
		DownloadPath       string   `json:"downloadPath"`
		Home               string   `json:"home"`
		Public             string   `json:"public"`
		Downloads          string   `json:"downloads"`
		Configs            string   `json:"configs"`
		Caches             string   `json:"caches"`
		Devices            []struct {
			DevicePath string `json:"devicePath"`
		} `json:"devices"`
		Tasks []struct {
			DevicePath string `json:"devicePath"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(body, &input); err != nil {
		return writeguard.Request{}, err
	}
	digest := sha256.Sum256(body)
	paramValues := map[string]string{"requestDigest": hex.EncodeToString(digest[:])}
	if action == "quickstart/set" || action == "quickstart/delete" {
		paramValues["configKey"] = input.ConfigKey
	}
	if action == "nas/disk/partition/mount" {
		paramValues["mountPoint"] = strings.TrimSpace(input.MountPoint)
		paramValues["sourcePath"] = input.Path
	}
	existingRaidMember := false
	if action == "raid/recover" && input.CheckRaidPartition {
		var diskID string
		for _, r := range s.Resources {
			if r.CurrentPath == input.MemberPath && r.Kind == "disk" {
				diskID = r.ID
			}
		}
		parts := []inventory.Resource{}
		for _, r := range s.Resources {
			if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == diskID {
				parts = append(parts, r)
			}
		}
		if diskID != "" && len(parts) == 1 && parts[0].Filesystem == "linux_raid_member" {
			existingRaidMember = true
			paramValues["existingRaidMember"] = input.MemberPath
		}
	}

	params, _ := json.Marshal(paramValues)
	req := writeguard.Request{Action: action, Targets: []writeguard.Target{}, Capabilities: []string{}, Parameters: params}
	add := func(path, mode string) error {
		if path == "" {
			return errors.New("TARGET_REQUIRED: 未提供明确目标")
		}
		var match inventory.Resource
		found := false
		for _, r := range s.Resources {
			if r.CurrentPath == path && r.Kind != "filesystem" && r.Kind != "unallocated-range" {
				match = r
				found = true
				break
			}
		}
		if !found && strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "/dev/") {
			best := 0
			for _, r := range s.Resources {
				if r.Kind == "filesystem" {
					for _, mount := range r.Mounts {
						clean := filepath.Clean(path)
						if (clean == mount || strings.HasPrefix(clean, strings.TrimRight(mount, "/")+"/")) && len(mount) > best {
							match = r
							found = true
							best = len(mount)
						}
					}
				}
			}
		}
		if !found {
			return errors.New("RESOURCE_MISSING: 无法定位目标来源")
		}
		for _, old := range req.Targets {
			if old.ID == match.ID {
				if old.Mode != mode {
					return errors.New("TARGET_ROLE_CONFLICT: 同一资源不能同时作为阵列与待清空成员")
				}
				return nil
			}
		}
		req.Targets = append(req.Targets, writeguard.Target{ID: match.ID, Mode: mode})
		return nil
	}
	addMany := func(paths []string, mode string) error {
		for _, path := range paths {
			if err := add(path, mode); err != nil {
				return err
			}
		}
		return nil
	}
	var err error
	switch action {
	case "raid/create":
		if err := writecommands.ValidateMemberCount(writecommands.NormalizeLevel(input.Level), len(input.DevicePaths)); err != nil {
			return writeguard.Request{}, err
		}
		seen := map[string]bool{}
		for _, path := range input.DevicePaths {
			if seen[path] {
				return writeguard.Request{}, errors.New("RAID_MEMBER_DUPLICATE: 成员不能重复")
			}
			seen[path] = true
		}
		level := input.Level
		if level == "jbod" {
			level = "linear"
		}
		req.Capabilities = []string{"raid", "partition", "raid:" + level}
		err = addMany(input.DevicePaths, "erase")
	case "raid/add", "raid/recover":
		req.Capabilities = []string{"raid"}
		if !existingRaidMember {
			req.Capabilities = append(req.Capabilities, "partition")
		}
		err = add(input.Path, "array")
		if err == nil {
			mode := "erase"
			if existingRaidMember {
				mode = "array"
			}
			err = add(input.MemberPath, mode)
		}
	case "raid/remove", "raid/delete":
		req.Capabilities = []string{"raid"}
		err = validateRaidImpact(s, input.Path, input.Members, input.MemberPath, input.MountPath, action)
		if err == nil {
			err = add(input.Path, "array")
		}
		if err == nil && action == "raid/remove" {
			err = add(input.MemberPath, "array")
		}
		if err == nil && action == "raid/delete" {
			err = addMany(input.Members, "array")
		}
	case "raid/autofix":
		for _, r := range s.Resources {
			if r.Kind == "md" && len(r.Mounts) > 0 {
				return req, errors.New("RAID_AUTOFIX_UNMOUNT_FIRST: 全局恢复会重启阵列服务，请先卸载已挂载阵列")
			}
		}
		req.Capabilities = []string{"raid"}
		for _, r := range s.Resources {
			if r.Kind == "md" || r.Filesystem == "linux_raid_member" {
				req.Targets = append(req.Targets, writeguard.Target{ID: r.ID, Mode: "array"})
			}
		}
	case "smart/test", "smart/config":
		req.Capabilities = []string{"smart"}
		paths := []string{}
		if input.DevicePath != "" {
			paths = append(paths, input.DevicePath)
		}
		for _, d := range input.Devices {
			paths = append(paths, d.DevicePath)
		}
		for _, d := range input.Tasks {
			paths = append(paths, d.DevicePath)
		}
		err = addMany(paths, "maintain")
	case "nas/disk/partition/mount":
		req.Capabilities = []string{"mount"}
		err = writeguard.ValidateMountDestination(s, input.Path, input.MountPoint)
		if err == nil {
			err = add(input.Path, "mount")
		}
	case "nas/disk/init", "nas/disk/partition/format", "nas/sandbox":
		req.Capabilities = []string{"ext4"}
		path := input.Path
		if path == "" && input.Name != "" {
			path = "/dev/" + input.Name
		}
		err = add(path, "erase")
	case "nas/disk/initrest":
		return req, errors.New("EXPLICIT_RANGE_REQUIRED: 系统尾部操作需要按真实范围重新预检")
	case "nas/sandbox/commit", "nas/sandbox/reset", "nas/sandbox/exit":
		req.Capabilities = []string{"sandbox"}
		for _, r := range s.Resources {
			if r.Kind == "filesystem" && r.Protected && !r.ReadOnly && r.Filesystem == "ext4" && len(r.Mounts) > 0 {
				req.Targets = append(req.Targets, writeguard.Target{ID: r.ID, Mode: "system-runtime"})
			}
		}
	case "guide/docker/transfer":
		err = add(input.Path, "use")
	case "guide/docker/switch":
		for _, r := range s.Resources {
			for _, consumer := range r.Consumers {
				if strings.HasPrefix(consumer.ID, "app:dockerd:") {
					// Starting/stopping the owning daemon is also necessary on its
					// existing system-root location. The runtime start guard validates
					// registered handoffs; this mode grants no formatting operation.
					req.Targets = append(req.Targets, writeguard.Target{ID: r.ID, Mode: "maintain"})
					break
				}
			}
		}
	case "guide/global-folders", "quickstart/set", "quickstart/delete":
		// These fixed handlers only update UCI path references; they do not
		// write the referenced disks. The global host lease serializes changes
		// even when the old path's source is currently missing.

	default:
		paths := []string{}
		for _, path := range []string{input.ConfigPath, input.DownloadPath} {
			if path != "" {
				paths = append(paths, path)
			}
		}
		err = addMany(paths, "use")
	}
	if err == nil {
		err = raidexec.ValidateSources(s, req)
	}
	return req, err
}

// Keep legacy output bounded without using the test HTTP recorder in production.
type legacyResponse struct {
	header   http.Header
	code     int
	body     bytes.Buffer
	overflow bool
}

func (w *legacyResponse) Header() http.Header { return w.header }
func (w *legacyResponse) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
}
func (w *legacyResponse) Write(raw []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	if w.body.Len()+len(raw) > 64*1024 {
		w.overflow = true
		return 0, errors.New("legacy response too large")
	}
	return w.body.Write(raw)
}

func validateRaidImpact(s inventory.Snapshot, path string, members []string, member, mountPath, action string) error {
	var array inventory.Resource
	found := false
	for _, r := range s.Resources {
		if r.CurrentPath == path && r.Kind == "md" {
			array = r
			found = true
			break
		}
	}
	if !found {
		return errors.New("ARRAY_MISSING: 无法确认目标阵列")
	}
	belongs := func(path string) bool {
		for _, id := range array.Parents {
			if r, ok := s.Resource(id); ok && r.CurrentPath == path {
				return true
			}
		}
		return false
	}
	if action == "raid/remove" && !belongs(member) {
		return errors.New("MEMBER_MISMATCH: 设备不属于目标阵列")
	}
	if action == "raid/delete" {
		// The provider refuses to stop an array with partitions. Reject the
		// same layout during preflight so no doomed task is ever admitted.
		for _, r := range s.Resources {
			if r.Kind != "partition" {
				continue
			}
			for _, parent := range r.Parents {
				if parent == array.ID {
					return errors.New("RAID_PARTITIONS_EXIST: 请先在硬盘与分区中释放用途并删除阵列分区")
				}
			}
		}
		seen := map[string]bool{}
		for _, path := range members {
			if seen[path] || !belongs(path) {
				return errors.New("MEMBER_MISMATCH: 删除成员必须与当前阵列一致")
			}
			seen[path] = true
		}
		if len(seen) != len(array.Parents) {
			return errors.New("MEMBER_MISMATCH: 删除成员清单不完整，请重新读取")
		}
		if mountPath != "" {
			own := false
			for _, r := range s.Resources {
				if r.ID == array.ID || (r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == array.ID) {
					for _, mount := range r.Mounts {
						if mount == mountPath {
							own = true
						}
					}
				}
			}
			if !own {
				return errors.New("MOUNT_MISMATCH: 卸载位置不属于目标阵列")
			}
		}
	}
	return nil
}

func replayableResponse(task execution.Task) bool {
	if task.State == "succeeded" {
		return true
	}
	if task.State != "failed" {
		return false
	}
	var envelope struct {
		Success *int `json:"success"`
	}
	return json.Unmarshal(task.Response, &envelope) == nil && envelope.Success != nil && *envelope.Success != 0
}
