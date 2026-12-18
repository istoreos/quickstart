package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

// Reuses only the four fixed, registered, unmounted fixture images. No physical
// disk or live array can be selected; memberFixtures checks consumers first.
func fixtureSectors(ctx context.Context, sector uint64) (map[string]any, error) {
	if sector != 512 && sector != 4096 {
		return nil, errors.New("invalid fixture sector")
	}
	members, pins, err := memberFixtures(ctx, 4)
	if err != nil {
		return nil, err
	}
	for _, pin := range pins {
		pin.Close()
	}
	result := map[string]any{"sectorBytes": sector, "status": "failed"}
	devices := []string{}
	for _, member := range members {
		root := strings.TrimSuffix(member, "p1")
		if _, err = labsource.Verify(filepath.Base(root)); err != nil {
			return result, err
		}
		raw, err := os.ReadFile("/sys/class/block/" + filepath.Base(root) + "/loop/backing_file")
		if err != nil {
			return result, err
		}
		image := strings.TrimSpace(string(raw))
		allowed := false
		for _, name := range []string{"m04-3d0a-members-0.img", "m04-3d0a-members-1.img", "m04-3d0a-members-2.img", "m04-3d0a-members-3.img"} {
			if image == filepath.Join(labsource.BaseDir, name) {
				allowed = true
			}
		}
		if !allowed {
			return result, errors.New("sector fixture image changed")
		}
		if _, err = run(ctx, nil, "losetup", "--detach", root); err != nil {
			return result, err
		}
		device, err := run(ctx, nil, "losetup", "--find", "--show", "--sector-size", strconv.FormatUint(sector, 10), "--partscan", image)
		if err != nil {
			return result, err
		}
		if _, err = labsource.Verify(filepath.Base(device)); err != nil {
			return result, err
		}
		if _, err = run(ctx, nil, "parted", "--script", device, "mklabel", "gpt"); err != nil {
			return result, err
		}
		actual, err := os.ReadFile("/sys/class/block/" + filepath.Base(device) + "/queue/logical_block_size")
		if err != nil || strings.TrimSpace(string(actual)) != strconv.FormatUint(sector, 10) {
			return result, errors.New("fixture sector did not change")
		}
		devices = append(devices, device)
	}
	result["status"] = "passed"
	result["devices"] = devices
	return result, nil
}
