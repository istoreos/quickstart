package ext4

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type blankReader interface {
	EmptyTable(context.Context, inventory.Resource) (GPT, error)
}

// EmptyTable is a conservative read-only probe. A blank lsblk field alone is
// insufficient: ambiguous signatures, nonzero edge metadata or failed probing
// cannot be presented as an empty new disk.
func (System) EmptyTable(ctx context.Context, disk inventory.Resource) (GPT, error) {
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return GPT{}, err
	}
	defer release()
	size, sector, err := geometry(disk)
	if err != nil {
		return GPT{}, err
	}
	if size < 32*1024*1024 {
		return GPT{}, errors.New("EDITOR_EMPTY_DISK_TOO_SMALL")
	}
	cmd := exec.CommandContext(ctx, "blkid", "-p", "-o", "export", disk.CurrentPath)
	raw, err := cmd.Output()
	var exit *exec.ExitError
	if len(raw) != 0 || !errors.As(err, &exit) || exit.ExitCode() != 2 {
		return GPT{}, errors.New("EDITOR_EMPTY_UNVERIFIED: 存在签名或空盘检查失败，保留可查看")
	}
	f, err := os.Open(disk.CurrentPath)
	if err != nil {
		return GPT{}, err
	}
	defer f.Close()
	const edge = 1024 * 1024
	data := make([]byte, 2*edge)
	if _, err = io.ReadFull(io.NewSectionReader(f, 0, edge), data[:edge]); err != nil {
		return GPT{}, err
	}
	if _, err = io.ReadFull(io.NewSectionReader(f, int64(size)-edge, edge), data[edge:]); err != nil {
		return GPT{}, err
	}
	for _, b := range data {
		if b != 0 {
			return GPT{}, errors.New("EDITOR_UNKNOWN_METADATA: 检测到未识别数据，不能视为空盘")
		}
	}
	return emptyGPT(size, sector, "empty:"+digest(data)), nil
}

func emptyGPT(size, sector uint64, proof string) GPT {
	total := size / sector
	entries := uint64(16384) / sector
	return GPT{Sector: sector, Total: total, First: 2 + entries, Last: total - 2 - entries, Count: 128, EntrySize: 128, EntryStart: 2, BackupEntries: total - 1 - entries, Entries: make([]byte, 16384), Digest: proof}
}
