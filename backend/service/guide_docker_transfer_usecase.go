package service

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/models"
)

type guideDockerTransferFacade interface {
	GetPartitionList(ctx context.Context) (*models.GuideDockerPartitionListResponse, error)
	Transfer(ctx context.Context, input GuideDockerTransferInput) (*models.GuideDockerTransferResponse, error)
}

var newGuideDockerTransferFacade = func() guideDockerTransferFacade {
	return newGuideDockerTransferService()
}

type GuideDockerTransferInput struct {
	Path         string
	Force        bool
	OverwriteDir bool
}

type GuideDockerTransferService struct {
	reader GuideDockerTransferReader
}

func newGuideDockerTransferService() *GuideDockerTransferService {
	return &GuideDockerTransferService{
		reader: newDefaultGuideDockerTransferReader(),
	}
}

func (service *GuideDockerTransferService) GetPartitionList(ctx context.Context) (*models.GuideDockerPartitionListResponse, error) {
	candidates, err := service.reader.ReadPartitionCandidates(ctx)
	if err != nil {
		return nil, err
	}
	resp := &models.GuideDockerPartitionListResponse{}
	result := &models.GuideDockerPartitionListResponseResult{PartitionList: make([]string, 0, len(candidates))}
	for _, candidate := range candidates {
		result.PartitionList = append(result.PartitionList, candidate.Path)
	}
	resp.Result = result
	return resp, nil
}

// Transfer keeps the legacy response type, but cannot bypass the durable plan.
func (service *GuideDockerTransferService) Transfer(ctx context.Context, input GuideDockerTransferInput) (*models.GuideDockerTransferResponse, error) {
	return nil, errors.New("DOCKER_MIGRATION_PLAN_REQUIRED: 请使用Docker存储迁移计划")
}
