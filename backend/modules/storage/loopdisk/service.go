package loopdisk

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func digest(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }

var actions = map[string]string{"create": "新建镜像并关联", "import": "关联已有镜像", "attach": "重新关联镜像", "detach": "解除关联并保留文件", "forget": "移除管理记录并保留文件", "delete": "删除自建镜像文件"}

func confirmation(p Parameters) string {
	if p.Action == "delete" {
		return p.Image.Name
	}
	return ""
}
func (s *Service) Preflight(ctx context.Context, d Draft, allowed bool) (Preview, error) {
	var out Preview
	var p Parameters
	plan, e := s.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		if actions[d.Action] == "" {
			return writeguard.Request{}, errors.New("LOOP_ACTION_INVALID")
		}
		if e := s.provider.Prerequisites(); e != nil {
			return writeguard.Request{}, e
		}
		st, raw, e := s.store.Load()
		if e != nil {
			return writeguard.Request{}, e
		}
		p = Parameters{Action: d.Action, Previous: digest(raw), Allocation: d.Allocation}
		if d.Action == "create" || d.Action == "import" {
			if len(st.Images) >= 128 {
				return writeguard.Request{}, errors.New("LOOP_IMAGE_LIMIT: 镜像登记已达128项上限")
			}
			if strings.TrimSpace(d.Name) == "" || len(d.Name) > 80 || strings.ContainsAny(d.Name, "\x00\r\n") || (d.Purpose != "test" && d.Purpose != "data") {
				return writeguard.Request{}, errors.New("LOOP_INPUT_INVALID: 请填写名称与用途")
			}
			var id [16]byte
			if _, e = rand.Read(id[:]); e != nil {
				return writeguard.Request{}, e
			}
			c, e := s.provider.Carrier(ctx, snapshot, d)
			if e != nil {
				return writeguard.Request{}, e
			}
			image := filebacking.Image{ID: hex.EncodeToString(id[:]), Name: d.Name, Purpose: d.Purpose, Carrier: c, Bytes: d.Bytes, Created: d.Action == "create", ReadOnly: d.ReadOnly, AutoAttach: d.AutoAttach, Phase: "detached"}
			if d.Action == "create" {
				image.Path = filepath.Join(c.MountPoint, "quickstart-images", image.ID+".img")
				size, e := strconv.ParseUint(d.Bytes, 10, 64)
				if e != nil || size < filebacking.MinBytes || size > filebacking.MaxBytes || d.Allocation != "sparse" && d.Allocation != "reserved" {
					return writeguard.Request{}, errors.New("LOOP_SIZE_INVALID: 镜像大小须为32MiB至64GiB，分配方式须明确")
				}
			} else {
				image.Path = d.Path
				item, e := s.provider.Inspect(ctx, image)
				if e != nil {
					return writeguard.Request{}, e
				}
				if len(item.Devices) > 0 {
					return writeguard.Request{}, errors.New("LOOP_ALREADY_ASSOCIATED: 原文件已有设备关联，请查看原管理者")
				}
				image = item.Image
			}
			for _, old := range st.Images {
				if old.Path == image.Path {
					return writeguard.Request{}, errors.New("LOOP_ALREADY_REGISTERED: 文件已登记，请从原记录管理")
				}
			}
			p.Image = image
		} else {
			image, ok := st.Images[d.ID]
			if !ok {
				return writeguard.Request{}, errors.New("LOOP_IMAGE_MISSING")
			}
			p.Image = image
			if d.Action == "attach" {
				p.Image.ReadOnly = d.ReadOnly
				p.Image.AutoAttach = d.AutoAttach
			}
			if d.Action == "detach" || d.Action == "forget" || d.Action == "delete" {
				p.Image.AutoAttach = false
			}
			if d.Action == "delete" && !image.Created {
				return writeguard.Request{}, errors.New("LOOP_EXTERNAL_FILE: 外部导入镜像仅允许解除关联和移除记录")
			}
		}
		if e = s.provider.Validate(ctx, snapshot, p); e != nil {
			return writeguard.Request{}, e
		}
		return writeguard.Request{Action: "loop-image", Targets: []writeguard.Target{{ID: p.Image.Carrier.ResourceID, Mode: "use"}}, Parameters: Encode(p)}, nil
	})
	if e != nil {
		return out, e
	}
	impact := "只改变所选镜像的管理/设备关联，不格式化、不创建分区，不自动接入应用。"
	if d.Action == "create" {
		impact = "在所选已挂载存储创建空白raw镜像并关联为文件虚拟磁盘；后续用途单独核对。"
	}
	if d.Action == "delete" {
		impact = "永久删除本产品创建的所选镜像文件；其中数据不可继续访问，不承诺自动回滚。"
	}
	if d.Action == "detach" || d.Action == "forget" {
		impact = "保留镜像文件和内容，关闭自动关联；解除只针对当前核实的映射，移除登记不释放文件空间。"
	}
	return Preview{Plan: plan, Image: p.Image, Confirmation: confirmation(p), Impact: impact, Steps: []string{"保存执行意图", "持锁核对镜像、载体和使用者", actions[d.Action], "读取内核实际关联与持久登记"}}, nil
}
func (s *Service) Apply(ctx context.Context, plan execution.Plan, key, typed string, ack, allowed bool) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	var p Parameters
	if plan.Request.Action != "loop-image" || json.Unmarshal(plan.Request.Parameters, &p) != nil || actions[p.Action] == "" || !ack || typed != confirmation(p) {
		return execution.Task{}, errors.New("LOOP_CONFIRMATION_INVALID")
	}
	if _, e := s.tasks.LookupKey(key); e == nil {
		return s.tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "原任务", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(e) {
		return execution.Task{}, e
	}
	var result filebacking.Image
	step := execution.Step{Name: actions[p.Action], Run: func(ctx context.Context) error {
		st, raw, e := s.store.Load()
		if e != nil {
			return e
		}
		if digest(raw) != p.Previous {
			return errors.New("LOOP_REGISTRY_CHANGED: 镜像登记已变化，请重新核对")
		}
		snapshot := s.reader.Snapshot(ctx, true)
		if e = s.provider.Validate(ctx, snapshot, p); e != nil {
			return e
		}
		if p.Action == "detach" {
			p.Image.Filesystems = filesystemReferences(snapshot, p.Image.ID)
		}
		image := p.Image
		image.Phase = "updating"
		image.LastError = ""
		st.Images[image.ID] = image
		raw, e = s.store.Save(st, raw)
		if e != nil {
			return e
		}
		result, e = s.provider.Execute(ctx, p)
		if result.ID == "" {
			result = p.Image
		}
		if e != nil {
			result.Phase = "failed"
			result.LastError = e.Error()
		} else {
			result.LastError = ""
		}
		if e == nil && (p.Action == "delete" || p.Action == "forget") {
			delete(st.Images, result.ID)
		} else {
			st.Images[result.ID] = result
		}
		if _, saveErr := s.store.Save(st, raw); saveErr != nil {
			return saveErr
		}
		return e
	}, Response: func() json.RawMessage {
		if result.ID == "" {
			return nil
		}
		return Encode(result)
	}}
	return s.tasks.Submit(ctx, plan, key, allowed, []execution.Step{step, {Verify: true, Name: "核对镜像与内核最终状态", Run: func(ctx context.Context) error {
		if p.Action == "delete" || p.Action == "forget" {
			st, _, e := s.store.Load()
			if e != nil {
				return e
			}
			if _, exists := st.Images[p.Image.ID]; exists {
				return errors.New("LOOP_RESULT_UNVERIFIED")
			}
			return nil
		}
		item, e := s.provider.Inspect(ctx, result)
		if e != nil {
			return e
		}
		if p.Action == "detach" && len(item.Devices) != 0 || p.Action != "detach" && len(item.Devices) != 1 {
			return errors.New("LOOP_RESULT_PENDING: 内核引用仍需核对")
		}
		return nil
	}}})
}

// Persist UUID references in the intent before clearing a device mapping. A crash
// must not make an existing boot mount look like an unreferenced image.
func filesystemReferences(snapshot inventory.Snapshot, imageID string) []string {
	related := map[string]bool{}
	for _, r := range snapshot.Resources {
		if r.Kind == "disk" && r.Identity.Key == "file-image:"+imageID {
			related[r.ID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, r := range snapshot.Resources {
			for _, parent := range r.Parents {
				if related[parent] && !related[r.ID] {
					related[r.ID] = true
					changed = true
				}
			}
		}
	}
	uuids := map[string]bool{}
	for _, r := range snapshot.Resources {
		if related[r.ID] && r.Kind == "filesystem" && r.Identity.UUID != "" {
			uuids[r.Identity.UUID] = true
		}
	}
	out := []string{}
	for uuid := range uuids {
		out = append(out, uuid)
	}
	sort.Strings(out)
	return out
}
func (s *Service) Status(ctx context.Context) Status {
	out := Status{Items: []Item{}, Capabilities: map[string]string{}}
	if e := s.provider.Prerequisites(); e != nil {
		out.Capabilities["manage"] = e.Error()
	}
	st, _, e := s.store.Load()
	if e != nil {
		out.Error = e.Error()
		return out
	}
	snapshot := s.reader.Snapshot(ctx, false)
	ids := []string{}
	for id := range st.Images {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		image := st.Images[id]
		item, e := s.provider.Inspect(ctx, image)
		if e != nil {
			item = Item{Image: image, State: "unknown", Reason: e.Error(), Devices: []string{}, Consumers: []string{}}
		} else {
			item.Consumers, _ = busy(snapshot, item.Devices)
			if len(item.Consumers) > 0 {
				item.State = "in-use"
			}
			if image.LastError != "" {
				item.Reason = image.LastError
			}
		}
		item.Allowed = map[string]string{}
		for _, action := range []string{"attach", "detach", "forget", "delete"} {
			p := Parameters{Action: action, Image: image}
			if reason := out.Capabilities["manage"]; reason != "" {
				item.Allowed[action] = reason
			} else if action == "delete" && !image.Created {
				item.Allowed[action] = "外部文件请在文件管理中处理"
			} else if e := s.provider.Validate(ctx, snapshot, p); e != nil {
				item.Allowed[action] = e.Error()
			} else {
				item.Allowed[action] = ""
			}
		}
		out.Items = append(out.Items, item)
	}
	return out
}

// Restore never replays a task. Only explicitly enabled, recorded images are reattached.
func (s *Service) Restore(ctx context.Context) error {
	return s.tasks.WithHostLease(ctx, func(ctx context.Context) error {
		st, raw, e := s.store.Load()
		if e != nil {
			return e
		}
		var failures []string
		ids := []string{}
		for id := range st.Images {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			image := st.Images[id]
			if !image.AutoAttach || image.Phase == "updating" || image.Phase == "failed" {
				continue
			}
			var prepareErr error
			if boot, ok := s.provider.(interface {
				PrepareCarrier(context.Context, filebacking.Image) error
			}); ok {
				prepareErr = boot.PrepareCarrier(ctx, image)
			}
			var item Item
			e := prepareErr
			if e == nil {
				item, e = s.provider.Inspect(ctx, image)
			}
			if e == nil && len(item.Devices) == 0 {
				p := Parameters{Action: "attach", Image: image}
				e = s.provider.Validate(ctx, s.reader.Snapshot(ctx, true), p)
				if e == nil {
					image, e = s.provider.Execute(ctx, p)
				}
			}
			if e == nil {
				if boot, ok := s.provider.(interface {
					BootMounts(context.Context, filebacking.Image) error
				}); ok {
					e = boot.BootMounts(ctx, image)
				}
			}
			if e != nil {
				image.LastError = e.Error()
				failures = append(failures, image.Name+": "+e.Error())
			} else {
				image.LastError = ""
				image.Phase = "attached"
			}
			old := st.Images[id]
			if string(Encode(old)) != string(Encode(image)) {
				st.Images[id] = image
				raw, e = s.store.Save(st, raw)
				if e != nil {
					return e
				}
			}
		}
		if len(failures) > 0 {
			return errors.New(strings.Join(failures, "；"))
		}
		return nil
	})
}
