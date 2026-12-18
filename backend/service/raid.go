package service

import (
	"context"
	"net/http"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/raid/writeflow"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
)

// 参考逻辑
// https://github.com/lisaac/luci-app-diskman/blob/6ba3005ebdf1faabc7e0c4889c95caa3c153cafb/applications/luci-app-diskman/luasrc/model/diskman.lua#L489
func RaidPostCreate(ctx context.Context, r *http.Request) (*models.NasDiskPartitionFormatResponse, error) {
	req := models.RaidCreateRequest{}
	err := getBody(&req, r)
	if err != nil {
		return nil, err
	}

	session, err := raidexec.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	store := &raidWriteFlowStore{session: session}
	rname, err := writeflow.NewService(store).Create(ctx, writeflow.CreateInput{
		Level:       req.Level,
		DevicePaths: req.DevicePaths,
	})
	if err != nil {
		return nil, err
	}
	// The array is the new partitionable device, not a filesystem. The next
	// action is the shared signed GPT editor: /dev/mdNpN is created first, and
	// only that real partition may be formatted or assigned to a storage pool.
	return &models.NasDiskPartitionFormatResponse{Result: &models.PartitionInfo{Path: rname, Name: filepath.Base(rname)}}, nil
}

// https://github.com/lisaac/luci-app-diskman/blob/6ba3005ebdf1faabc7e0c4889c95caa3c153cafb/applications/luci-app-diskman/luasrc/model/diskman.lua#L335
func RaidGetList(ctx context.Context) (*models.RaidListResponse, error) {
	model := models.RaidListResponseResult{}
	disks, err := newRaidInventoryService().List(ctx)
	if err != nil {
		return nil, err
	}
	model.Disks = disks
	resp := models.RaidListResponse{Result: &model}
	return &resp, nil
}

// https://github.com/lisaac/luci-app-diskman/blob/6ba3005ebdf1faabc7e0c4889c95caa3c153cafb/applications/luci-app-diskman/luasrc/model/cbi/diskman/partition.lua#L103
func RaidPostDelete(ctx context.Context, r *http.Request) (*models.SDKNormalResponse, error) {
	req := models.RaidDeleteRequest{}
	err := getBody(&req, r)
	if err != nil {
		return nil, err
	}

	session, err := raidexec.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if err := newRaidWriteFlowService(session).Delete(ctx, writeflow.DeleteInput{
		Path:      req.Path,
		MountPath: req.MountPath,
		Members:   req.Members,
	}); err != nil {
		return nil, err
	}
	success := models.ResponseSuccess(int64(0))
	resp := models.SDKNormalResponse{Success: &success}
	return &resp, nil
}

// https://github.com/lisaac/luci-app-diskman/blob/6ba3005ebdf1faabc7e0c4889c95caa3c153cafb/applications/luci-app-diskman/luasrc/model/cbi/diskman/disks.lua#L246
func RaidGetCreateList(ctx context.Context) (*models.RaidCreateListResponse, error) {
	model := models.RaidCreateListResponseResult{}
	members, err := newRaidInventoryService().CreateList(ctx)
	if err != nil {
		return nil, err
	}
	model.Members = members
	req := models.RaidCreateListResponse{Result: &model}
	return &req, nil
}

// 扩容
func RaidPostAdd(ctx context.Context, r *http.Request) (*models.SDKNormalResponse, error) {
	req := models.RaidRecoverRequest{}
	err := getBody(&req, r)
	if err != nil {
		return nil, err
	}
	session, err := raidexec.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if err := newRaidWriteFlowService(session).Add(ctx, writeflow.MemberInput{
		Path:       req.Path,
		MemberPath: req.MemberPath,
	}); err != nil {
		return nil, err
	}
	success := models.ResponseSuccess(int64(0))
	resp := models.SDKNormalResponse{Success: &success}
	return &resp, nil
}

// 扩容raid后，删除磁盘raid的容量就不会变化了，目前并没有设计扩容的反相操作
func RaidPostRemove(ctx context.Context, r *http.Request) (*models.SDKNormalResponse, error) {
	req := models.RaidRemoveRequest{}
	err := getBody(&req, r)
	if err != nil {
		return nil, err
	}
	session, err := raidexec.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if err := newRaidWriteFlowService(session).Remove(ctx, writeflow.MemberInput{
		Path:       req.Path,
		MemberPath: req.MemberPath,
	}); err != nil {
		return nil, err
	}
	success := models.ResponseSuccess(int64(0))
	resp := models.SDKNormalResponse{Success: &success}
	return &resp, nil
}

func RaidPostRecover(ctx context.Context, r *http.Request) (*models.SDKNormalResponse, error) {
	req := models.RaidRecoverRequest{}
	err := getBody(&req, r)
	if err != nil {
		return nil, err
	}
	session, err := raidexec.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if err := newRaidWriteFlowService(session).Recover(ctx, writeflow.RecoverInput{
		Path:               req.Path,
		MemberPath:         req.MemberPath,
		CheckRaidPartition: req.CheckRaidPartition,
	}); err != nil {
		return nil, err
	}
	success := models.ResponseSuccess(int64(0))
	resp := models.SDKNormalResponse{Success: &success}
	return &resp, nil
}

func RaidPostDetail(ctx context.Context, r *http.Request) (*models.RaidDetailResponse, error) {
	req := models.RaidDetailRequest{}
	err := getBody(&req, r)
	if err != nil {
		return nil, err
	}

	model := models.RaidDetailResponseResult{}
	detail, err := newRaidInventoryService().Detail(ctx, req.Path)
	if err != nil {
		return nil, err
	}
	model.Detail = detail
	resp := models.RaidDetailResponse{Result: &model}
	return &resp, nil
}

// 自动检测raid分区重新生成mdadm config
func RaidAutoFix(ctx context.Context) (*models.SDKNormalResponse, error) {
	session, err := raidexec.OpenConfig(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	configRevision := []byte(nil)
	if err := mdadmconfig.NewService(raidMdadmConfigStore{session: session, expectedConfig: &configRevision}).AutoFix(ctx); err != nil {
		return nil, err
	}

	success := models.ResponseSuccess(int64(0))
	resp := models.SDKNormalResponse{Success: &success}
	return &resp, nil
}
