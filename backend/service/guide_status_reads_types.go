package service

import "github.com/istoreos/quickstart/backend/models"

type GuideDdnstoStatusSnapshot struct {
	DeviceID string
	Runtime  *models.DdnstoRuntime
}

type GuideDDNSStatusSnapshot struct {
	IPV4Domain   string
	IPV6Domain   string
	DdnstoDomain string
}
