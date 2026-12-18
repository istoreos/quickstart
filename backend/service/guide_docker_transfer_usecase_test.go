package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/models"
)

type fakeGuideDockerTransferFacade struct {
	partitionListResp  *models.GuideDockerPartitionListResponse
	partitionListErr   error
	partitionListCalls int

	transferResp   *models.GuideDockerTransferResponse
	transferErr    error
	transferInputs []GuideDockerTransferInput
}

func (facade *fakeGuideDockerTransferFacade) GetPartitionList(ctx context.Context) (*models.GuideDockerPartitionListResponse, error) {
	facade.partitionListCalls++
	return facade.partitionListResp, facade.partitionListErr
}

func (facade *fakeGuideDockerTransferFacade) Transfer(ctx context.Context, input GuideDockerTransferInput) (*models.GuideDockerTransferResponse, error) {
	facade.transferInputs = append(facade.transferInputs, input)
	return facade.transferResp, facade.transferErr
}

type fakeGuideDockerTransferReader struct {
	root       *GuideDockerRootSnapshot
	rootErr    error
	candidates []*GuideDockerPartitionCandidate
	candErr    error
}

func (reader *fakeGuideDockerTransferReader) ReadDockerRootPath(ctx context.Context) (*GuideDockerRootSnapshot, error) {
	return reader.root, reader.rootErr
}

func (reader *fakeGuideDockerTransferReader) ReadPartitionCandidates(ctx context.Context) ([]*GuideDockerPartitionCandidate, error) {
	return reader.candidates, reader.candErr
}

func TestGuideDockerTransferServiceBuildsPartitionListResponse(t *testing.T) {
	service := GuideDockerTransferService{
		reader: &fakeGuideDockerTransferReader{
			candidates: []*GuideDockerPartitionCandidate{
				{Path: "/mnt/a/docker"},
				{Path: "/mnt/b/docker"},
			},
		},
	}

	resp, err := service.GetPartitionList(context.Background())
	if err != nil {
		t.Fatalf("unexpected partition-list error: %v", err)
	}
	if resp == nil || resp.Result == nil {
		t.Fatalf("expected partition-list payload, got %#v", resp)
	}
	if !reflect.DeepEqual(resp.Result.PartitionList, []string{"/mnt/a/docker", "/mnt/b/docker"}) {
		t.Fatalf("unexpected partition-list result: %#v", resp.Result.PartitionList)
	}
}

func TestLegacyDockerTransferCannotCopyOverwriteOrSwitchEvenWithForce(t *testing.T) {
	service := newGuideDockerTransferService()
	for _, input := range []GuideDockerTransferInput{{Path: "/mnt/new/docker"}, {Path: "/mnt/new/docker", Force: true, OverwriteDir: true}, {Path: "/mnt/new/docker", Force: true}} {
		response, err := service.Transfer(context.Background(), input)
		if err == nil || response != nil || !strings.Contains(err.Error(), "DOCKER_MIGRATION_PLAN_REQUIRED") {
			t.Fatalf("unsafe legacy transfer: %+v %v", response, err)
		}
	}
}
func TestGuideDockerTransferPartitionListPropagatesReadErrors(t *testing.T) {
	expected := errors.New("candidates failed")
	service := GuideDockerTransferService{reader: &fakeGuideDockerTransferReader{candErr: expected}}
	if _, err := service.GetPartitionList(context.Background()); !errors.Is(err, expected) {
		t.Fatal(err)
	}
}

func TestServiceBackendGetGuideDockerPartitionListCompatibility(t *testing.T) {
	orig := newGuideDockerTransferFacade
	defer func() { newGuideDockerTransferFacade = orig }()

	facade := &fakeGuideDockerTransferFacade{
		partitionListResp: &models.GuideDockerPartitionListResponse{
			Result: &models.GuideDockerPartitionListResponseResult{
				PartitionList: []string{"/mnt/a/docker", "/mnt/b/docker"},
			},
		},
	}
	newGuideDockerTransferFacade = func() guideDockerTransferFacade { return facade }

	resp, err := (&ServiceBackend{}).GetGuideDockerPartList(context.Background())
	if err != nil {
		t.Fatalf("unexpected GetGuideDockerPartList error: %v", err)
	}
	if facade.partitionListCalls != 1 {
		t.Fatalf("expected one partition-list call, got %d", facade.partitionListCalls)
	}
	if !reflect.DeepEqual(resp, facade.partitionListResp) {
		t.Fatalf("expected passthrough response, got %#v", resp)
	}
}

func TestServiceBackendGetGuideDockerPartitionListCompatibilityPropagatesErrors(t *testing.T) {
	orig := newGuideDockerTransferFacade
	defer func() { newGuideDockerTransferFacade = orig }()

	serviceErr := errors.New("partition list failed")
	newGuideDockerTransferFacade = func() guideDockerTransferFacade {
		return &fakeGuideDockerTransferFacade{partitionListErr: serviceErr}
	}

	if _, err := (&ServiceBackend{}).GetGuideDockerPartList(context.Background()); !errors.Is(err, serviceErr) {
		t.Fatalf("expected GetGuideDockerPartList error, got %v", err)
	}
}

func TestServiceBackendPostGuideDockerTransferCompatibility(t *testing.T) {
	orig := newGuideDockerTransferFacade
	defer func() { newGuideDockerTransferFacade = orig }()

	facade := &fakeGuideDockerTransferFacade{
		transferResp: &models.GuideDockerTransferResponse{
			Result: &models.GuideDockerTransferResponseResult{
				Path:             "/mnt/new/docker",
				EmptyPathWarning: true,
			},
		},
	}
	newGuideDockerTransferFacade = func() guideDockerTransferFacade { return facade }

	req := httptest.NewRequest("POST", "/guide/docker-transfer", strings.NewReader(`{"path":"/mnt/new/docker","force":true,"overwriteDir":false}`))
	resp, err := (&ServiceBackend{}).PostGuideDockerTransfer(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected PostGuideDockerTransfer error: %v", err)
	}
	if len(facade.transferInputs) != 1 {
		t.Fatalf("expected one transfer call, got %d", len(facade.transferInputs))
	}
	if facade.transferInputs[0].Path != "/mnt/new/docker" || !facade.transferInputs[0].Force || facade.transferInputs[0].OverwriteDir {
		t.Fatalf("unexpected transfer delegation input: %#v", facade.transferInputs[0])
	}
	if !reflect.DeepEqual(resp, facade.transferResp) {
		t.Fatalf("expected passthrough response, got %#v", resp)
	}
}

func TestServiceBackendPostGuideDockerTransferCompatibilityPropagatesErrors(t *testing.T) {
	orig := newGuideDockerTransferFacade
	defer func() { newGuideDockerTransferFacade = orig }()

	serviceErr := errors.New("docker transfer failed")
	newGuideDockerTransferFacade = func() guideDockerTransferFacade {
		return &fakeGuideDockerTransferFacade{transferErr: serviceErr}
	}

	req := httptest.NewRequest("POST", "/guide/docker-transfer", strings.NewReader(`{"path":"/mnt/new/docker","force":false,"overwriteDir":false}`))
	if _, err := (&ServiceBackend{}).PostGuideDockerTransfer(context.Background(), req); !errors.Is(err, serviceErr) {
		t.Fatalf("expected PostGuideDockerTransfer error, got %v", err)
	}
}

func TestDockerTransferToolCompatibility(t *testing.T) {
	orig := newGuideDockerTransferFacade
	defer func() { newGuideDockerTransferFacade = orig }()

	facade := &fakeGuideDockerTransferFacade{
		transferResp: &models.GuideDockerTransferResponse{},
	}
	newGuideDockerTransferFacade = func() guideDockerTransferFacade { return facade }

	if err := DockerTransferTool("/mnt/new/docker"); err != nil {
		t.Fatalf("unexpected DockerTransferTool error: %v", err)
	}
	if len(facade.transferInputs) != 1 {
		t.Fatalf("expected one transfer call, got %d", len(facade.transferInputs))
	}
	if facade.transferInputs[0].Path != "/mnt/new/docker" || !facade.transferInputs[0].Force || facade.transferInputs[0].OverwriteDir {
		t.Fatalf("unexpected DockerTransferTool delegation input: %#v", facade.transferInputs[0])
	}
}

func TestDockerTransferToolCompatibilityPreservesWarningAndErrorSemantics(t *testing.T) {
	orig := newGuideDockerTransferFacade
	defer func() { newGuideDockerTransferFacade = orig }()

	newGuideDockerTransferFacade = func() guideDockerTransferFacade {
		return &fakeGuideDockerTransferFacade{
			transferResp: &models.GuideDockerTransferResponse{
				Result: &models.GuideDockerTransferResponseResult{
					Path:             "/mnt/new/docker",
					EmptyPathWarning: true,
				},
			},
		}
	}
	if err := DockerTransferTool("/mnt/new/docker"); err == nil || err.Error() != "目标路径不为空" {
		t.Fatalf("expected DockerTransferTool warning error, got %v", err)
	}

	serviceErr := errors.New("docker transfer failed")
	newGuideDockerTransferFacade = func() guideDockerTransferFacade {
		return &fakeGuideDockerTransferFacade{transferErr: serviceErr}
	}
	if err := DockerTransferTool("/mnt/new/docker"); !errors.Is(err, serviceErr) {
		t.Fatalf("expected DockerTransferTool error, got %v", err)
	}
}
