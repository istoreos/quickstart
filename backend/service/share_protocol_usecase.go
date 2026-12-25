package service

import (
	"context"
	"fmt"

	"github.com/digineo/go-uci"
	"github.com/istoreos/quickstart/backend/models"
	shareprotocol "github.com/istoreos/quickstart/backend/modules/share/protocol"
	"github.com/istoreos/quickstart/backend/utils"
)

type shareProtocolFacade interface {
	WebdavConfig(ctx context.Context) (*models.ShareProtocolWebdavConfig, error)
	UpdateWebdav(ctx context.Context, input models.ShareProtocolWebdavConfig) error
	SambaConfig(ctx context.Context) (*models.ShareProtocolSambaConfig, error)
	UpdateSamba(ctx context.Context, input models.ShareProtocolSambaConfig) error
	Runtime(ctx context.Context) (*models.ShareRuntimeConfig, error)
	UpdateRuntime(ctx context.Context, input models.ShareRuntimeConfig) error
}

var newShareProtocol = func() shareProtocolFacade {
	return shareprotocol.NewService(defaultShareProtocolStore{})
}

type defaultShareProtocolStore struct{}

func (store defaultShareProtocolStore) ReadRuntime(ctx context.Context) (shareprotocol.RuntimeRecord, error) {
	if err := uci.LoadConfig("unishare", true); err != nil {
		return shareprotocol.RuntimeRecord{}, err
	}
	record := shareprotocol.RuntimeRecord{}
	if value, ok := uci.GetLast("unishare", "@global[0]", "enabled"); ok {
		record.Enabled = value == "1"
	}
	if sections, ok := uci.GetSections("unishare", "share"); ok {
		for _, section := range sections {
			values, _ := uci.Get("unishare", section, "proto")
			for _, value := range values {
				record.Samba = record.Samba || value == "samba"
				record.Webdav = record.Webdav || value == "webdav"
			}
		}
	}
	return record, nil
}

func (store defaultShareProtocolStore) UpdateRuntime(ctx context.Context, input models.ShareRuntimeConfig) error {
	enabled := 0
	if input.Enabled {
		enabled = 1
	}
	commands := []string{fmt.Sprintf("set unishare.@global[0].enabled=%d", enabled)}
	if sections, ok := uci.GetSections("unishare", "share"); ok {
		for _, section := range sections {
			commands = append(commands,
				fmt.Sprintf("del_list unishare.%v.proto=samba", section),
				fmt.Sprintf("del_list unishare.%v.proto=webdav", section),
			)
			if input.Samba {
				commands = append(commands, fmt.Sprintf("add_list unishare.%v.proto=samba", section))
			}
			if input.Webdav {
				commands = append(commands, fmt.Sprintf("add_list unishare.%v.proto=webdav", section))
			}
		}
	}
	commands = append(commands, "commit unishare")
	return utils.UCIBatchRun(ctx, commands, "/etc/init.d/unishare reload", 0)
}

func (store defaultShareProtocolStore) ReadWebdav(ctx context.Context) (shareprotocol.WebdavRecord, error) {
	if err := uci.LoadConfig("unishare", true); err != nil {
		return shareprotocol.WebdavRecord{}, err
	}

	record := shareprotocol.WebdavRecord{}
	if value, ok := uci.GetLast("unishare", "@global[0]", "webdav_port"); ok {
		record.Port = value
	}
	return record, nil
}

func (store defaultShareProtocolStore) UpdateWebdav(ctx context.Context, input models.ShareProtocolWebdavConfig) error {
	ucicmdList := []string{
		fmt.Sprintf("set unishare.@global[0].webdav_port=%v", input.Port),
		"commit unishare",
	}
	return utils.UCIBatchRun(ctx, ucicmdList, "/etc/init.d/unishare reload", 0)
}

func (store defaultShareProtocolStore) ReadSamba(ctx context.Context) (shareprotocol.SambaRecord, error) {
	if err := uci.LoadConfig("samba4", true); err != nil {
		return shareprotocol.SambaRecord{}, err
	}

	record := shareprotocol.SambaRecord{}
	if value, ok := uci.GetLast("samba4", "@samba[0]", "workgroup"); ok {
		record.Workgroup = value
	}
	if value, ok := uci.GetLast("samba4", "@samba[0]", "description"); ok {
		record.Description = value
	}
	if value, ok := uci.GetLast("samba4", "@samba[0]", "disable_netbios"); ok {
		record.DisableNetbios = value
	}
	if value, ok := uci.GetLast("samba4", "@samba[0]", "macos"); ok {
		record.Macos = value
	}
	if value, ok := uci.GetLast("samba4", "@samba[0]", "allow_legacy_protocols"); ok {
		record.AllowLegacyProtocols = value
	}
	return record, nil
}

func (store defaultShareProtocolStore) UpdateSamba(ctx context.Context, input models.ShareProtocolSambaConfig) error {
	ucicmdList := []string{
		fmt.Sprintf("set samba4.@samba[0].workgroup=%v", input.Workgroup),
		fmt.Sprintf("set samba4.@samba[0].description=%v", input.Description),
	}

	if input.DisableNetbios {
		ucicmdList = append(ucicmdList, fmt.Sprintf("set samba4.@samba[0].disable_netbios=%v", 1))
	} else {
		ucicmdList = append(ucicmdList, "del samba4.@samba[0].disable_netbios")
	}

	if input.EnableMacosCompatible {
		ucicmdList = append(ucicmdList, fmt.Sprintf("set samba4.@samba[0].macos=%v", 1))
	} else {
		ucicmdList = append(ucicmdList, "del samba4.@samba[0].macos")
	}

	if input.AllowLegacy {
		ucicmdList = append(ucicmdList, fmt.Sprintf("set samba4.@samba[0].allow_legacy_protocols=%v", 1))
	} else {
		ucicmdList = append(ucicmdList, "del samba4.@samba[0].allow_legacy_protocols")
	}
	ucicmdList = append(ucicmdList, "commit samba4")

	return utils.UCIBatchRun(ctx, ucicmdList, "/etc/init.d/samba4 reload", 0)
}
