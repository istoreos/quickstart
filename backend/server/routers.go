package server

import (
	"net/http"

	"github.com/istoreos/quickstart/backend/modules/homeconfig"
	"github.com/istoreos/quickstart/backend/modules/network/egress"
	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/service"
	"github.com/julienschmidt/httprouter"
)

func RouterInit(serviceBackend *service.ServiceBackend) http.Handler {
	router := httprouter.New()

	registerNetworkRoutes(router, serviceBackend)
	egress.RegisterRoutes(router, egress.Default())
	registerSystemRoutes(router, serviceBackend)
	registerAppRoutes(router, serviceBackend)
	registerRaidRoutes(router, serviceBackend)
	registerSmartRoutes(router, serviceBackend)
	storageReader := inventory.New(inventory.SystemHost{})
	storageTasks := execution.New(storageReader, "/etc/quickstart/storage/tasks")
	raidConfirmations := storage.NewRaidConfirmations(storageTasks)
	alerts := attention.New(attention.NativeSource{Reader: storageReader, Tasks: storageTasks}, storageTasks, nil, attention.StatePath)
	maint, backups, sandbox, rootPoints := registerStorageRoutes(router, storageReader, storageTasks, alerts)
	storage.RegisterAttentionRoutes(router, alerts, storageTasks)
	if serviceBackend != nil {
		serviceBackend.StorageMaintenance = maint
		serviceBackend.StorageAttention = alerts
		serviceBackend.StorageBackups = backups
		serviceBackend.StorageSandbox = sandbox
		serviceBackend.StorageRootPoints = rootPoints
	}
	storage.RegisterRaidConfirmationRoutes(router, raidConfirmations)
	registerStorageRaidDiscoveryRoute(router)
	registerQuickstartRoutes(router, serviceBackend)
	registerHomeConfigRoutes(router)
	registerNasRoutes(router, serviceBackend)
	registerGuideCoreRoutes(router, serviceBackend)
	registerGuideStorageRoutes(router, serviceBackend)
	registerGuideDDNSRoutes(router, serviceBackend)
	registerShareRoutes(router, serviceBackend)
	registerWirelessRoutes(router, serviceBackend)
	router = lanControlRouterInit(router, serviceBackend)

	return secureHTTP(storage.LegacyWritesWithRaidConfirmations(router, storageReader, storageTasks, raidConfirmations), storage.Authorizer(homeconfig.LocalSession, storage.LocalReadGrant))
}

func UnixRouterInit(serviceBackend *service.ServiceBackend) http.Handler {
	router := httprouter.New()

	registerLCDRoutes(router, serviceBackend)
	dhnsRouterInit(router, serviceBackend)

	return router
}
