package server

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/loopdisk"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/purpose"
	"github.com/istoreos/quickstart/backend/modules/storage/raidrestore"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/istoreos/quickstart/backend/service"
	"github.com/julienschmidt/httprouter"
)

func registerStorageRoutes(router *httprouter.Router, reader *inventory.Collector, manager *execution.Manager, alerts *attention.Service) (*maintenance.Service, *recovery.Backups, *sandboxapp.Service, *recovery.RootService) {
	storage.RegisterRaidRestoreRoutes(router, raidrestore.New(reader, manager, raidrestore.Native{Reader: reader, ReadConfigured: service.RaidConfiguredArrays, SaveSelected: service.SaveSelectedRaidConfiguration}))
	storage.RegisterLoopRoutes(router, loopdisk.New(reader, manager, loopdisk.Native{Reader: reader}, filebacking.Store{Path: filebacking.RegistryPath}))
	maint := maintenance.New(reader, manager, maintenance.Native{Reader: reader}, maintenance.StatePath)
	storage.RegisterMaintenanceRoutes(router, maint)
	planner := ext4.New(reader, manager, ext4.System{})
	planner.SetMountNamer(service.NewDefaultNasDiskLifecycleService().GenerateMountPoint)
	apps := lvm.New(reader, manager, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	apps.SetInitialAlias(func(ctx context.Context, id, key, name string) error {
		return alerts.InitialAlias(ctx, attention.Binding{ID: id, Identity: key}, name)
	})
	apps.SetVolumeLabel(func(id, key string) string {
		state, err := alerts.State()
		if err == nil {
			for _, alias := range state.Aliases {
				if alias.Binding.ID == id && alias.Binding.Identity == key {
					return alias.Name
				}
			}
		}
		return ""
	})
	hosts := hostapp.New(reader, manager, hostapp.Native{Reader: reader}, hostapp.Store{Path: hostapp.StatePath})
	purposes := purpose.New(reader, manager, ext4.System{}, planner, apps)
	purposes.SetHostReceiver(hosts)
	planner.SetEditorOwners(purposes)
	storage.RegisterRoutes(router, storage.WithLayoutOperations(reader, planner, apps, purposes))
	storage.RegisterEXT4Routes(router, planner)
	storage.RegisterLayoutRoutes(router, planner, apps, purposes)
	storage.RegisterTaskRoutes(router, manager)
	storage.RegisterHostRoutes(router, hosts)
	pointOwner := recovery.PointOwners{LightHost: recovery.OwnerPoints{Native: hostapp.Native{Reader: reader}, Store: hostapp.Store{Path: hostapp.StatePath}}, System: recovery.SystemPoints{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}}}
	storage.RegisterRecoveryRoutes(router, recovery.New(reader, manager, pointOwner).WithCache(recovery.PointCachePath))
	backups := recovery.NewBackups(reader, manager, pointOwner, recovery.Engine{}, recovery.BackupStatePath)
	storage.RegisterBackupRoutes(router, backups)
	storage.RegisterDockerRoutes(router, dockerapp.New(reader, manager, dockerapp.Native{Reader: reader}, dockerapp.Store{Path: dockerapp.StatePath}))
	sandbox := sandboxapp.Service{Reader: reader, Tasks: manager, Preparation: sandboxapp.Native{Reader: reader}, Ownership: ownership.Store{Path: ownership.Path}}
	storage.RegisterSandboxRoutes(router, sandbox)
	rootPoints := recovery.NewRootService(reader, manager, freeze.Native{})
	storage.RegisterRootPointRoutes(router, rootPoints)
	return maint, backups, &sandbox, rootPoints
}
