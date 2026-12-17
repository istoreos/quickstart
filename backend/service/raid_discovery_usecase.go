package service

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
)

func RaidDiscovery(ctx context.Context) mdadmconfig.Discovery {
	return mdadmconfig.Discover(ctx, raidMdadmConfigStore{})
}
