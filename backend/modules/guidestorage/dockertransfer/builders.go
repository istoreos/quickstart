package dockertransfer

import (
	"strconv"

	"github.com/istoreos/quickstart/backend/models"
)

type PartitionCandidate struct {
	MountPoint string
	Filesystem string
	SizeBytes  uint64
	Path       string
}

func BuildPartitionCandidates(disks []*models.NasDiskInfo) []*PartitionCandidate {
	candidates := make([]*PartitionCandidate, 0)
	for _, device := range disks {
		for _, part := range device.Childrens {
			if part.IsSystemRoot || part.IsReadOnly || part.MountPoint == "" {
				continue
			}
			switch part.Filesystem {
			case "squashfs", "ntfs", "vfat", "exfat", "swap":
				continue
			}
			sizeBytes, _ := strconv.ParseUint(part.SizeInt, 10, 64)
			if sizeBytes <= 8*1024*1024*1024 {
				continue
			}
			candidates = append(candidates, &PartitionCandidate{
				MountPoint: part.MountPoint,
				Filesystem: part.Filesystem,
				SizeBytes:  sizeBytes,
				Path:       part.MountPoint + "/docker",
			})
		}
	}
	return candidates
}
