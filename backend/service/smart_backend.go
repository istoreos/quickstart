package service

import (
	"context"
	"errors"
	"golang.org/x/sys/unix"
	"os/exec"

	"github.com/istoreos/quickstart/backend/models"
	smartconfig "github.com/istoreos/quickstart/backend/modules/smart/config"
)

func (backend *ServiceBackend) GetSmartList(ctx context.Context) (*models.SmartListResponse, error) {
	return SmartGetList(ctx)
}

func (backend *ServiceBackend) GetSmartLog(ctx context.Context) (*models.SmartLogResponse, error) {
	return SmartGetLog(ctx)
}

func (backend *ServiceBackend) GetSmartConfig(ctx context.Context) (*models.SmartConfigResponse, error) {
	resp, err := SmartGetConfig(ctx)
	if err != nil {
		return nil, err
	}
	if backend.StorageMaintenance != nil {
		if err = backend.StorageMaintenance.ProjectLegacy(ctx, resp.Result); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (backend *ServiceBackend) PostSmartConfig(ctx context.Context, req models.SmartConfigRequest) (*models.SmartConfigResponse, error) {
	if backend.StorageMaintenance != nil {
		if _, err := exec.LookPath("smartd"); err != nil || unix.Access("/etc/init.d/smartd", unix.X_OK) != nil {
			return nil, errors.New("SMART温度监测服务或启动脚本缺失，原配置未改")
		}
		if err := smartconfig.Validate(&req); err != nil {
			return nil, err
		}
		err := backend.StorageMaintenance.ConfigureLegacy(ctx, req, func() error { return smartSetConfig(ctx, &req) })
		if err != nil {
			return nil, err
		}
		return backend.GetSmartConfig(ctx)
	}
	return SmartPostConfigTyped(ctx, req)
}

func (backend *ServiceBackend) PostSmartTest(ctx context.Context, req models.SmartTestRequest) (*models.SmartTestResponse, error) {
	if backend.StorageMaintenance != nil {
		report, err := backend.StorageMaintenance.LegacyTest(ctx, req)
		if err != nil {
			return nil, err
		}
		return &models.SmartTestResponse{Result: &models.SmartTestResponseResult{State: report.State, Result: report.Message}}, nil
	}
	return SmartPostTestTyped(ctx, req)
}

func (backend *ServiceBackend) PostSmartTestResult(ctx context.Context, req models.SmartTestResultRequest) (*models.SmartTestResultResponse, error) {
	return SmartPostTestResultTyped(ctx, req)
}

func (backend *ServiceBackend) PostSmartAttributeResult(ctx context.Context, req models.SmartAttributeResultRequest) (*models.SmartAttributeResultResponse, error) {
	return SmartPostAttributeResultTyped(ctx, req)
}

func (backend *ServiceBackend) PostSmartExtendResult(ctx context.Context, req models.SmartExtendResultRequest) (*models.SmartExtendResultResponse, error) {
	return SmartPostExtendResultTyped(ctx, req)
}
