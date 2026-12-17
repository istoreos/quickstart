package lvm

import (
	"context"
	"errors"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func number(value string) (uint64, error) {
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil || strconv.FormatUint(n, 10) != value {
		return 0, errors.New("LVM_INTEGER_UNKNOWN: 容量必须为可信十进制整数")
	}
	return n, nil
}
func blockBytes(r inventory.Resource) (uint64, error) {
	if r.Capacity.BlockBytes == nil {
		return 0, errors.New("LVM_SIZE_UNKNOWN")
	}
	return number(*r.Capacity.BlockBytes)
}

// Internal native/test seam; callers use Service's fixed Preflight/Apply/Describe.
type Bound interface {
	Close()
	CreatePV(context.Context, ownership.Pool) error
	CreateVG(context.Context, ownership.Pool) error
	CreatePool(context.Context, ownership.Pool, uint64, uint64, uint64) error
	SetFullPolicy(context.Context, ownership.Pool) error
	CreateVolume(context.Context, ownership.Pool, ownership.Volume, uint64) error
	GrowVolume(context.Context, ownership.Pool, ownership.Volume, uint64) error
	DeleteVolume(context.Context, ownership.Pool, ownership.Volume) error
	FormatVolume(context.Context, inventory.Resource, string) error
	GrowFilesystem(context.Context, inventory.Resource, string) error
}
type Provider interface {
	Open(context.Context, inventory.Resource, func(context.Context) error) (Bound, error)
	MetadataBytes(context.Context, uint64, uint64, int) (uint64, error)
	ValidateFormat(context.Context, uint64) error
	GPT(context.Context, inventory.Resource) (ext4.GPT, error)
}
