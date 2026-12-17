package lvm

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvmguard"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (s *Session) growByIdentity(ctx context.Context, p ownership.Pool, v ownership.Volume, size uint64) error {
	dir, err := lvmguard.Directory(ctx, inventory.SystemHost{})
	if err != nil {
		return err
	}
	lock, err := lvmguard.Acquire(dir, p.VGName)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = s.verify(ctx); err != nil {
		return err
	}
	// The standard VG lock is already held. Both report and resize explicitly
	// skip reacquiring it, while the waiting supervisor inherits this lock FD.
	raw, err := (inventory.SystemHost{}).Output(ctx, "lvs", "--readonly", "--nolocking", "--reportformat", "json", "-o", "lv_uuid,vg_uuid", "--devices", s.alias, "--nohints", p.VGName+"/"+v.Name)
	if err != nil {
		return err
	}
	var report struct {
		Reports []struct {
			LVs []struct {
				LVUUID string `json:"lv_uuid"`
				VGUUID string `json:"vg_uuid"`
			} `json:"lv"`
		} `json:"report"`
	}
	if err = json.Unmarshal(raw, &report); err != nil {
		return err
	}
	if len(report.Reports) != 1 || len(report.Reports[0].LVs) != 1 || report.Reports[0].LVs[0].LVUUID != v.UUID || report.Reports[0].LVs[0].VGUUID != p.VGUUID {
		return errors.New("LVM_GROW_IDENTITY_CHANGED: VG锁内核对的LV/VG UUID不符，未扩容")
	}
	_, err = s.runWithFiles(ctx, []*os.File{lock}, "在VG锁内扩大已核实UUID的LV", "lvextend", "--yes", "--nolocking", "--size", strconv.FormatUint(size/512, 10)+"s", "--devices", s.alias, "--nohints", p.VGName+"/"+v.Name)
	return err
}
