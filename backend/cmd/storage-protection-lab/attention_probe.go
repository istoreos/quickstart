package main

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func sampleFaultAttention(ctx context.Context) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	service := attention.New(attention.NativeSource{Reader: reader, Tasks: tasks}, tasks, nil, attention.StatePath)
	state, err := service.State()
	if err != nil {
		return nil, err
	}
	if state.Channel.Enabled {
		return nil, errors.New("fixture requires notifications to remain disabled")
	}
	// Sample records only. Never run the sender or enable a notification channel.
	if err = service.Sample(ctx); err != nil {
		return nil, err
	}
	return service.State()
}
