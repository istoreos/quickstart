package ext4

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type gptRepairProvider interface {
	InspectGPTRepair(context.Context, inventory.Resource) (GPTRepairScan, error)
	RepairGPT(context.Context, inventory.Resource, string) error
}

type GPTRepairPreview struct {
	Plan         execution.Plan       `json:"plan"`
	Health       GPTHealth            `json:"health"`
	Disk         inventory.Resource   `json:"disk"`
	Backup       GPTRepairBeforeImage `json:"backup"`
	Confirmation string               `json:"confirmation"`
	Steps        []string             `json:"steps"`
}

type GPTRepairDiagnostics struct {
	Disk   inventory.Resource   `json:"disk"`
	Health GPTHealth            `json:"health"`
	Backup GPTRepairBeforeImage `json:"backup"`
}

type gptRepairParameters struct {
	Disk          inventory.Resource   `json:"disk"`
	Health        GPTHealth            `json:"health"`
	Before        GPTRepairBeforeImage `json:"before"`
	UsageRevision string               `json:"usageRevision"`
}

func (m *Service) inspectGPTRepair(ctx context.Context, s inventory.Snapshot, disk inventory.Resource) (GPTRepairScan, error) {
	provider, ok := m.provider.(gptRepairProvider)
	if !ok {
		return GPTRepairScan{}, errors.New("GPT_REPAIR_PROVIDER_UNAVAILABLE")
	}
	scan, err := provider.InspectGPTRepair(ctx, disk)
	if err != nil {
		return scan, err
	}
	if scan.Health.State == "repairable-relocation" || scan.Health.State == "healthy" {
		if err = checkGPTPartitionMap(s, disk, scan.Health); err != nil {
			scan.Health.State = "ambiguous"
			scan.Health.Reason = err.Error()
		}
	}
	return scan, nil
}

func (m *Service) GPTRepairHealth(ctx context.Context, diskID string, allowed bool) (GPTHealth, error) {
	if !allowed {
		return GPTHealth{}, errors.New("PERMISSION_DENIED")
	}
	s := m.reader.Snapshot(ctx, true)
	disk, ok := s.Resource(diskID)
	if !ok || disk.Kind != "disk" {
		return GPTHealth{}, errors.New("DISK_REQUIRED")
	}
	if disk.PartitionTable != "gpt" {
		return GPTHealth{State: "not-gpt"}, nil
	}
	scan, err := m.inspectGPTRepair(ctx, s, disk)
	return scan.Health, err
}

func (m *Service) GPTRepairDiagnostics(ctx context.Context, diskID string, allowed bool) (GPTRepairDiagnostics, error) {
	if !allowed {
		return GPTRepairDiagnostics{}, errors.New("PERMISSION_DENIED")
	}
	s := m.reader.Snapshot(ctx, true)
	disk, ok := s.Resource(diskID)
	if !ok || disk.Kind != "disk" || disk.PartitionTable != "gpt" {
		return GPTRepairDiagnostics{}, errors.New("GPT_DISK_REQUIRED")
	}
	scan, err := m.inspectGPTRepair(ctx, s, disk)
	return GPTRepairDiagnostics{Disk: disk, Health: scan.Health, Backup: scan.Before}, err
}

func (m *Service) PreflightGPTRepair(ctx context.Context, diskID string, allowed bool) (GPTRepairPreview, error) {
	var p gptRepairParameters
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		disk, ok := s.Resource(diskID)
		if !ok || disk.Kind != "disk" || disk.PartitionTable != "gpt" {
			return writeguard.Request{}, errors.New("DISK_REQUIRED")
		}
		scan, e := m.inspectGPTRepair(ctx, s, disk)
		if e != nil {
			return writeguard.Request{}, e
		}
		if scan.Health.State != "repairable-relocation" {
			return writeguard.Request{}, errors.New("GPT_REPAIR_UNAVAILABLE: " + scan.Health.Reason)
		}
		p = gptRepairParameters{disk, scan.Health, scan.Before, s.UsageRevision}
		raw, e := json.Marshal(p)
		if e != nil {
			return writeguard.Request{}, e
		}
		return writeguard.Request{Action: "gpt-metadata-repair", Targets: []writeguard.Target{{ID: disk.ID, Mode: "gpt-metadata"}}, Capabilities: []string{"partition"}, GPTRepair: &writeguard.GPTRepair{DiskID: disk.ID, BeforeDigest: scan.Health.Digest, EntriesDigest: scan.Health.EntriesDigest}, Parameters: raw}, nil
	})
	if err != nil {
		return GPTRepairPreview{}, err
	}
	return GPTRepairPreview{Plan: plan, Health: p.Health, Disk: p.Disk, Backup: p.Before, Confirmation: gptRepairConfirmation(p.Disk), Steps: []string{"保存并核对修复前元数据", "迁移备份 GPT 并更新主表", "读回核对原有分区"}}, nil
}

func (m *Service) checkGPTRepairBefore(ctx context.Context, p gptRepairParameters) error {
	s := m.reader.Snapshot(ctx, true)
	disk, ok := s.Resource(p.Disk.ID)
	if !ok || disk.Identity != p.Disk.Identity || disk.Revision != p.Disk.Revision || disk.CurrentPath != p.Disk.CurrentPath || s.UsageRevision != p.UsageRevision {
		return errors.New("GPT_REPAIR_SOURCE_CHANGED")
	}
	scan, err := m.inspectGPTRepair(ctx, s, disk)
	if err != nil {
		return err
	}
	if scan.Health.State != "repairable-relocation" || scan.Health.Digest != p.Health.Digest || scan.Health.EntriesDigest != p.Health.EntriesDigest || !sameGPTBefore(scan.Before, p.Before) {
		return errors.New("GPT_REPAIR_SOURCE_CHANGED")
	}
	return nil
}

func sameGPTBefore(a, b GPTRepairBeforeImage) bool {
	return bytes.Equal(a.MBR, b.MBR) && bytes.Equal(a.Primary, b.Primary) && bytes.Equal(a.Entries, b.Entries) && bytes.Equal(a.OldEntries, b.OldEntries) && bytes.Equal(a.OldHeader, b.OldHeader) && bytes.Equal(a.TailEntries, b.TailEntries) && bytes.Equal(a.TailHeader, b.TailHeader)
}

func (m *Service) ApplyGPTRepair(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	if plan.Request.Action != "gpt-metadata-repair" || plan.Request.GPTRepair == nil {
		return execution.Task{}, errors.New("GPT_REPAIR_PLAN_INVALID")
	}
	var p gptRepairParameters
	if json.Unmarshal(plan.Request.Parameters, &p) != nil || p.Disk.ID == "" || p.Health.State != "repairable-relocation" || p.Health.Digest != plan.Request.GPTRepair.BeforeDigest || p.Health.EntriesDigest != plan.Request.GPTRepair.EntriesDigest || plan.Request.GPTRepair.DiskID != p.Disk.ID {
		return execution.Task{}, errors.New("GPT_REPAIR_PLAN_INVALID")
	}
	if !acknowledged || strings.TrimSpace(typed) != gptRepairConfirmation(p.Disk) {
		return execution.Task{}, errors.New("CONFIRMATION_REQUIRED: 请核对硬盘身份与保留分区")
	}
	if err := m.tasks.Validate(ctx, plan, allowed); err != nil {
		return execution.Task{}, err
	}
	if err := m.checkGPTRepairBefore(ctx, p); err != nil {
		return execution.Task{}, err
	}
	provider, ok := m.provider.(gptRepairProvider)
	if !ok {
		return execution.Task{}, errors.New("GPT_REPAIR_PROVIDER_UNAVAILABLE")
	}
	steps := []execution.Step{
		{Name: "保存并核对修复前元数据", Run: func(ctx context.Context) error { return m.checkGPTRepairBefore(ctx, p) }},
		{Name: "迁移备份 GPT 并更新主表", Run: func(ctx context.Context) error { return provider.RepairGPT(ctx, p.Disk, p.Health.Digest) }},
		{Name: "读回核对原有分区", Run: func(ctx context.Context) error {
			s := m.reader.Snapshot(ctx, true)
			disk, exists := s.Resource(p.Disk.ID)
			if !exists || disk.Identity != p.Disk.Identity || disk.ReadOnly {
				return errors.New("GPT_REPAIR_READBACK_FAILED")
			}
			scan, e := provider.InspectGPTRepair(ctx, disk)
			if e != nil || scan.Health.State != "healthy" {
				return errors.New("GPT_REPAIR_READBACK_FAILED")
			}
			table, e := m.provider.GPT(ctx, disk)
			if e != nil || digest(table.Entries) != p.Health.EntriesDigest {
				return errors.New("GPT_REPAIR_PARTITIONS_CHANGED")
			}
			return checkGPTRepairKernel(s, disk, p.Health)
		}},
	}
	return m.tasks.Submit(ctx, plan, key, allowed, steps)
}
