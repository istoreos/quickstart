package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Read-only comparison of the old fault observer's full /proc scan with the
// exact production block probe. It never creates a point or sends a signal.
func diagnoseRootPointObserverM4(ctx context.Context) (map[string]any, error) {
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-POINTS-20261130" {
		return nil, errors.New("ROOT_POINT_EXCLUSIVE_COW_REQUIRED")
	}
	r := map[string]any{"kind": "readonly-root-point-observer-comparison", "productionPlanAcceptance": false}
	var samples []map[string]any
	for _, scanning := range []bool{false, true, false} {
		probeCtx, cancel := context.WithCancel(ctx)
		done := make(chan int, 1)
		go func() {
			count := 0
			defer func() { done <- count }()
			if !scanning {
				return
			}
			tick := time.NewTicker(5 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-probeCtx.Done():
					return
				case <-tick.C:
				}
				entries, e := os.ReadDir("/proc")
				if e != nil {
					return
				}
				for _, entry := range entries {
					pid, e := strconv.Atoi(entry.Name())
					if e == nil && pid > 1 {
						os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
						count++
					}
				}
			}
		}()
		start := time.Now()
		out, e := (inventory.SystemHost{}).Output(probeCtx, "lsblk", "--json", "--bytes", "--output", "NAME,KNAME,PATH,PKNAME,MAJ:MIN,TYPE,SIZE,RO,WWN,SERIAL,MODEL,TRAN,PTTYPE,PARTUUID,PARTLABEL,FSTYPE,UUID,LABEL,LOG-SEC,FSSIZE,FSUSED,FSAVAIL,MOUNTPOINTS")
		sample := map[string]any{"scanning": scanning, "seconds": time.Since(start).Seconds(), "outputBytes": len(out)}
		cancel()
		sample["processStatReads"] = <-done
		if e != nil {
			sample["error"] = e.Error()
		}
		samples = append(samples, sample)
	}
	r["samples"] = samples
	return r, nil
}
