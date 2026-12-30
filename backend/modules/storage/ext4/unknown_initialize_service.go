package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type unknownMetadataProvider interface {
	ProbeUnknownMetadata(context.Context, inventory.Resource) (string, error)
}

type UnknownInitializePreview struct {
	Plan         execution.Plan     `json:"plan"`
	Device       inventory.Resource `json:"device"`
	Confirmation string             `json:"confirmation"`
	Steps        []string           `json:"steps"`
}

type unknownInitializeParameters struct {
	Device        inventory.Resource `json:"device"`
	EdgeDigest    string             `json:"edgeDigest"`
	UsageRevision string             `json:"usageRevision"`
}

func (m *Service) unknownInitializeBefore(ctx context.Context, p unknownInitializeParameters) (writeguard.Request, writeguard.Check, error) {
	provider, ok := m.provider.(unknownMetadataProvider)
	if !ok {
		return writeguard.Request{}, writeguard.Check{}, errors.New("UNKNOWN_INITIALIZE_PROVIDER_UNAVAILABLE")
	}
	s := m.reader.Snapshot(ctx, true)
	device, ok := s.Resource(p.Device.ID)
	if !ok || device.Identity != p.Device.Identity || device.Revision != p.Device.Revision || device.CurrentPath != p.Device.CurrentPath || s.UsageRevision != p.UsageRevision {
		return writeguard.Request{}, writeguard.Check{}, errors.New("UNKNOWN_INITIALIZE_SOURCE_CHANGED")
	}
	proof, err := provider.ProbeUnknownMetadata(ctx, device)
	if err != nil || proof != p.EdgeDigest {
		return writeguard.Request{}, writeguard.Check{}, errors.New("UNKNOWN_INITIALIZE_METADATA_CHANGED")
	}
	if err = m.editorIdle(ctx, []inventory.Resource{device}, false); err != nil {
		return writeguard.Request{}, writeguard.Check{}, err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return writeguard.Request{}, writeguard.Check{}, err
	}
	req := writeguard.Request{Action: "unknown-initialize-gpt", Targets: []writeguard.Target{{ID: device.ID, Mode: "erase"}}, Capabilities: []string{"partition"}, UnknownInitialize: &writeguard.UnknownInitialize{DeviceID: device.ID, EdgeDigest: proof}, Parameters: raw}
	check, err := writeguard.Evaluate(s, req, true)
	return req, check, err
}

func (m *Service) PreflightUnknownInitialize(ctx context.Context, deviceID string, allowed bool) (UnknownInitializePreview, error) {
	var p unknownInitializeParameters
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		device, ok := s.Resource(deviceID)
		if !ok || device.Kind != "md" && device.Kind != "disk" {
			return writeguard.Request{}, errors.New("UNKNOWN_INITIALIZE_DEVICE_INVALID")
		}
		provider, ok := m.provider.(unknownMetadataProvider)
		if !ok {
			return writeguard.Request{}, errors.New("UNKNOWN_INITIALIZE_PROVIDER_UNAVAILABLE")
		}
		if e := m.editorIdle(ctx, []inventory.Resource{device}, false); e != nil {
			return writeguard.Request{}, e
		}
		proof, e := provider.ProbeUnknownMetadata(ctx, device)
		if e != nil {
			return writeguard.Request{}, e
		}
		p = unknownInitializeParameters{Device: device, EdgeDigest: proof, UsageRevision: s.UsageRevision}
		raw, e := json.Marshal(p)
		if e != nil {
			return writeguard.Request{}, e
		}
		return writeguard.Request{Action: "unknown-initialize-gpt", Targets: []writeguard.Target{{ID: device.ID, Mode: "erase"}}, Capabilities: []string{"partition"}, UnknownInitialize: &writeguard.UnknownInitialize{DeviceID: device.ID, EdgeDigest: proof}, Parameters: raw}, nil
	})
	if err != nil {
		return UnknownInitializePreview{}, err
	}
	return UnknownInitializePreview{Plan: plan, Device: p.Device, Confirmation: p.Device.Name, Steps: []string{"核对设备身份、占用和旧数据痕迹", "仅初始化设备的空 GPT 分区表", "读回确认 GPT 与空分区布局"}}, nil
}

func (m *Service) ApplyUnknownInitialize(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool) (execution.Task, error) {
	if !allowed || plan.Request.Action != "unknown-initialize-gpt" || plan.Request.UnknownInitialize == nil {
		return execution.Task{}, errors.New("UNKNOWN_INITIALIZE_PLAN_INVALID")
	}
	var p unknownInitializeParameters
	if json.Unmarshal(plan.Request.Parameters, &p) != nil || p.Device.Kind != "md" && p.Device.Kind != "disk" || p.Device.ID == "" || p.EdgeDigest != plan.Request.UnknownInitialize.EdgeDigest || p.Device.ID != plan.Request.UnknownInitialize.DeviceID || len(p.EdgeDigest) != 64 {
		return execution.Task{}, errors.New("UNKNOWN_INITIALIZE_PLAN_INVALID")
	}
	if !acknowledged || typed != p.Device.Name {
		return execution.Task{}, errors.New("CONFIRMATION_REQUIRED: 请核对设备并输入名称")
	}
	if err := m.tasks.Validate(ctx, plan, allowed); err != nil {
		return execution.Task{}, err
	}
	req, check, err := m.unknownInitializeBefore(ctx, p)
	if err != nil || check.Fingerprint != plan.Check.Fingerprint {
		return execution.Task{}, errors.New("UNKNOWN_INITIALIZE_SOURCE_CHANGED")
	}
	steps := []execution.Step{
		{Name: "再次核对设备与旧数据痕迹", Run: func(ctx context.Context) error {
			_, current, err := m.unknownInitializeBefore(ctx, p)
			if err != nil || current.Fingerprint != check.Fingerprint {
				return errors.New("UNKNOWN_INITIALIZE_SOURCE_CHANGED")
			}
			return nil
		}},
		{Name: "初始化设备空 GPT", Run: func(ctx context.Context) (runErr error) {
			coordinator, ok := m.provider.(editorCoordinator)
			if !ok {
				return errors.New("UNKNOWN_INITIALIZE_HOTPLUG_UNAVAILABLE")
			}
			guarded, release, err := coordinator.BeginEditor(ctx, filepath.Base(p.Device.CurrentPath))
			if err != nil {
				return err
			}
			defer func() { runErr = errors.Join(runErr, release()) }()
			_, current, err := m.unknownInitializeBefore(guarded, p)
			if err != nil || current.Fingerprint != check.Fingerprint {
				return errors.New("UNKNOWN_INITIALIZE_SOURCE_CHANGED")
			}
			if err = m.provider.RunBlock(guarded, "初始化设备空 GPT", "parted", BlockIntent{Source: p.Device, Request: req, Fingerprint: check.Fingerprint, UnknownDigest: p.EdgeDigest, UsageRevision: p.UsageRevision}, "--script", p.Device.CurrentPath, "mklabel", "gpt"); err != nil {
				return fmt.Errorf("UNKNOWN_INITIALIZE_RESULT_UNCONFIRMED: 写入或内核重读未确认，请查询设备当前状态，不要重复初始化: %w", err)
			}
			return nil
		}},
		{Name: "确认设备分区表", Run: func(ctx context.Context) error {
			deadline := time.Now().Add(8 * time.Second)
			for {
				s := m.reader.Snapshot(ctx, true)
				device, ok := s.Resource(p.Device.ID)
				if !ok || device.Identity != p.Device.Identity || device.Filesystem != "" {
					return errors.New("UNKNOWN_INITIALIZE_READBACK_FAILED")
				}
				if device.PartitionTable == "gpt" {
					table, err := m.provider.GPT(ctx, device)
					if err == nil {
						parts, partErr := table.Partitions()
						if partErr == nil && len(parts) == 0 {
							return nil
						}
					}
				}
				if time.Now().After(deadline) {
					return errors.New("UNKNOWN_INITIALIZE_READBACK_FAILED: 写入后尚未确认空 GPT；请查询原任务和实际设备，不要重复执行")
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
		}},
	}
	return m.tasks.Submit(ctx, plan, key, allowed, steps)
}
