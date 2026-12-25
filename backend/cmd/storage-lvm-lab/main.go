// storage-lvm-lab uses only this task's newly enrolled image. Native probes are
// distinct from production signed-plan acceptance and never select physical disks.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"golang.org/x/sys/unix"
)

func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "root and explicit fixed probe required")
		os.Exit(1)
	}
	duration := 3 * time.Minute
	if os.Args[1] == "generic-lifecycle" || os.Args[1] == "generic-lost-result" || os.Args[1] == "generic-finish-lost-result" {
		duration = 30 * time.Minute
	}
	if os.Args[1] == "pressure-probe" || os.Args[1] == "pressure-resume-probe" {
		duration = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	var r map[string]any
	var err error
	switch os.Args[1] {
	case "diagnose-root-point-observer-owned-cow-m4":
		r, err = diagnoseRootPointObserverM4(ctx)
	case "inspect-root-points-batch-owned-cow-m4":
		r, err = inspectRootPointBatchM4(ctx)
	case "watch-root-backend-loss-owned-cow-m4":
		r, err = watchRootBackendLossM4(ctx, "r1")
	case "watch-root-backend-loss-r2-owned-cow-m4":
		r, err = watchRootBackendLossM4(ctx, "r2")
	case "watch-root-backend-loss-r3-owned-cow-m4":
		r, err = watchRootBackendLossM4(ctx, "r3")
	case "watch-root-delete-backend-loss-r1-owned-cow-m4":
		r, err = watchRootBackendLossM4(ctx, "delete-r1")
	case "read-root-point-owned-cow-m4":
		r, err = readRootPointM4(ctx)
	case "start-root-point-owned-cow-m4":
		r, err = startRootPointM4(ctx, "root-point-owned-cow-m4", "r2")
	case "start-root-point-parent-loss-owned-cow-m4":
		r, err = startRootPointM4(ctx, "root-point-parent-loss-owned-cow-m4", "loss-r1")
	case "root-point-parent-loss-owned-cow-m4":
		r, err = rootPointM4(ctx, "qs-m4f-root-point-parent-loss-r1")
	case "root-point-parent-loss-r2-owned-cow-m4":
		r, err = rootPointM4(ctx, "qs-m4f-root-point-parent-loss-r2")
	case "start-root-point-parent-loss-r2-owned-cow-m4":
		r, err = monitorRootPointLossM4(ctx, "r2")
	case "start-root-point-parent-loss-r3-owned-cow-m4":
		r, err = monitorRootPointLossM4(ctx, "r3")
	case "root-point-parent-loss-r3-owned-cow-m4":
		r, err = rootPointM4(ctx, "qs-m4f-root-point-parent-loss-r3")
	case "start-root-point-parent-loss-r4-owned-cow-m4":
		r, err = monitorRootPointLossM4(ctx, "r4")
	case "root-point-parent-loss-r4-owned-cow-m4":
		ready := os.NewFile(3, "lab-acceptance-signal")
		defer ready.Close()
		r, err = rootPointWithAcceptanceM4(ctx, "qs-m4f-root-point-parent-loss-r4", func() error {
			_, err := ready.Write([]byte{1})
			return err
		})
	case "inspect-root-point-parent-loss-owned-cow-m4":
		r, err = inspectLostRootPointM4(ctx, "qs-m4f-root-point-parent-loss-r1")
	case "inspect-root-point-parent-loss-r2-owned-cow-m4":
		r, err = inspectLostRootPointM4(ctx, "qs-m4f-root-point-parent-loss-r2")
	case "inspect-root-point-parent-loss-r3-owned-cow-m4":
		r, err = inspectLostRootPointM4(ctx, "qs-m4f-root-point-parent-loss-r3")
	case "inspect-root-point-parent-loss-r4-owned-cow-m4":
		r, err = inspectLostRootPointM4(ctx, "qs-m4f-root-point-parent-loss-r4")
	case "root-point-owned-cow-m4":
		r, err = rootPointM4(ctx, "qs-m4f-root-point-create-r1")
	case "start-root-point-after-pool-owned-cow-m4":
		r, err = startRootPointM4(ctx, "root-point-after-pool-owned-cow-m4", "pool-r1")
	case "root-point-after-pool-owned-cow-m4":
		r, err = rootPointM4(ctx, "qs-m4f-root-point-after-pool-r1")
	case "inspect-journal-extra1-copy":
		r, err = journalExtra1(ctx)
	case "inspect-root-early-exclusive-m4", "root-early-m4-worker":
		r, err = inspectRootEarlyM4(ctx, os.Args[1] == "root-early-m4-worker")
	case "enable-root-exclusive-m4":
		r, err = enableRootM4(ctx, 0)
	case "resume-root-exclusive-m4":
		r, err = enableRootM4(ctx, 2)
	case "resume-root-exclusive-m4-r3":
		r, err = enableRootM4(ctx, 3)
	case "resume-root-extra1-final-copy":
		r, err = enableRootM4(ctx, 4)
	case "resume-root-laterboot-owned-copy":
		r, err = enableRootM4(ctx, 5)
	case "inspect-sandbox-startup":
		r, err = inspectSandboxStartup(ctx)
	case "generic-lost-result", "generic-finish-lost-result":
		r, err = genericLostResult(ctx, os.Args[1] == "generic-finish-lost-result")
	case "generic-lifecycle":
		r, err = genericLifecycle(ctx)
	case "save-m05-boot":
		r, err = saveBoot(ctx)
	case "restore-m05-boot":
		r, err = restoreBoot(ctx)
	case "verify-m05-boot":
		r, err = verifyBoot(ctx)
	case "retention-discard-probe", "retention-discard-resume-probe", "retention-discard-verified-probe":
		r, err = retentionProbe(ctx, os.Args[1] != "retention-discard-probe", os.Args[1] != "retention-discard-resume-probe")
	case "grow-identity-probe":
		r, err = growIdentityProbe(ctx)
	case "serve-layout":
		err = serveLayout()
	case "pressure-probe", "pressure-resume-probe":
		r, err = pressureProbe(ctx, os.Args[1] == "pressure-resume-probe")
	case "verify-purpose-scoped-fault-4k":
		r, err = verifyPurposeFault(ctx)
	case "purpose-layout-512", "purpose-layout-4k", "purpose-scoped-512", "purpose-scoped-fault-4k", "purpose-free-4k", "purpose-layout-verified-4k":
		r, err = purposeProbe(ctx, os.Args[1])
	case "supervisor-probe":
		r, err = supervisorProbe(ctx)
	case "supervisor-worker":
		r, err = supervisorWorker(ctx)
	case "delete-docker-volume-preserve-management":
		r, err = deleteVolumePreserveSibling(ctx)
	case "grow-docker-filesystem-online":
		r, err = volumeOnlineGrow(ctx)
	case "prepare-volume-file", "verify-volume-file":
		r, err = volumeFile(ctx, os.Args[1] == "prepare-volume-file")
	case "create-4k-docker-volume", "create-docker-volume", "create-lighthost-management-volume", "grow-lighthost-management-volume", "grow-docker-volume", "delete-docker-volume", "grow-docker-filesystem", "finish-docker-volume":
		r, err = signedVolume(ctx, os.Args[1])
	case "signed-create-pool":
		r, err = signedPool(ctx)
	case "inspect-native-pool":
		r = map[string]any{"kind": "native-readonly-inspection", "productionPlanAcceptance": false, "inventory": inventory.New(inventory.SystemHost{}).Snapshot(ctx, true)}
		var status string
		status, err = command(ctx, "dmsetup", "status", "--target", "thin-pool", "--noflush")
		r["kernelStatus"] = status
	case "native-pool-probe", "native-pool-resume-probe", "native-existing-vg-pool-probe":
		r, err = probe(ctx, os.Args[1] != "native-pool-probe", os.Args[1] == "native-existing-vg-pool-probe")
	default:
		err = errors.New("unsupported probe")
	}
	if r == nil {
		r = map[string]any{}
	}
	if err != nil {
		r["status"] = "failed"
		r["error"] = err.Error()
	} else {
		r["status"] = "passed"
	}
	json.NewEncoder(os.Stdout).Encode(r)
	if err != nil {
		os.Exit(1)
	}
}

func inspectSandboxStartup(ctx context.Context) (map[string]any, error) {
	result := map[string]any{"kind": "sandbox-startup-prerequisites-only", "productionApplyAccepted": false, "rootLVEnabled": false}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(string(boot)) != "02f1a888-39c0-4a20-988f-c286bb453008" {
		return result, errors.New("EXCLUSIVE_M4_VM_REQUIRED")
	}
	serial, err := os.ReadFile("/sys/class/block/nvme0n1/device/serial")
	if err != nil || strings.TrimSpace(string(serial)) != "QS-M4-ROOT-20261130" {
		return result, errors.New("EXCLUSIVE_M4_NVME_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	s := reader.Snapshot(ctx, true)
	status := (sandboxapp.Service{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}}).Status(ctx)
	if status.Current == nil || status.Current.Kind != "base" || status.Current.UUID != "aeff47af-c4e3-43a2-a78b-92f13cfe5655" {
		return result, errors.New("M4_BASE_ROOT_REQUIRED")
	}
	base, ok := s.Resource(status.Current.ResourceID)
	if !ok {
		return result, errors.New("M4_BASE_RESOURCE_MISSING")
	}
	var source inventory.Resource
	for _, r := range s.Resources {
		if r.Kind == "disk" && r.CurrentPath == "/dev/nvme0n1" {
			source = r
		}
	}
	if source.ID == "" || !source.Identity.Reliable || source.Filesystem != "" || len(source.Mounts) > 0 || len(source.Consumers) > 0 {
		return result, errors.New("M4_BLANK_NVME_REQUIRED")
	}
	id, err := (sandboxapp.Native{Reader: reader}).Check(ctx, source, base)
	if err != nil {
		return result, err
	}
	result["firmwareId"] = id
	result["bootId"] = status.BootID
	result["sourceIdentity"] = source.Identity.Key
	result["sourcePath"] = source.CurrentPath
	return result, nil
}
func command(ctx context.Context, tool string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, tool, args...)
	lease.Attach(ctx, c)
	var diagnostic strings.Builder
	c.Stderr = &diagnostic
	raw, err := c.Output()
	if err != nil {
		return string(raw), fmt.Errorf("%s: %w: %s", tool, err, diagnostic.String())
	}
	return strings.TrimSpace(string(raw)), nil
}
func probe(ctx context.Context, resume, existingVG bool) (map[string]any, error) {
	result := map[string]any{"kind": "native-adapter-probe", "productionPlanAcceptance": false}
	lock, err := os.OpenFile("/etc/quickstart/storage/writer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return result, err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return result, err
	}
	ctx = lease.WithLock(ctx, lock)
	image := filepath.Join(labsource.BaseDir, "m05-3d0a-native-pool.img")
	device := ""
	if resume {
		if _, err = labsource.VerifyImage(image); err != nil {
			return result, err
		}
		raw, e := command(ctx, "losetup", "-j", image)
		if e != nil {
			return result, e
		}
		if strings.Count(raw, "\n") != 0 {
			return result, errors.New("ambiguous existing fixture")
		}
		device, _, _ = strings.Cut(raw, ":")
	} else {
		f, e := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return result, e
		}
		err = f.Truncate(1024 * 1024 * 1024)
		if err == nil {
			err = f.Sync()
		}
		f.Close()
		if err != nil {
			return result, err
		}
		if err = labsource.Enroll(image); err != nil {
			return result, err
		}
		device, err = command(ctx, "losetup", "--find", "--show", "--partscan", image)
	}
	if err != nil {
		return result, err
	}
	key, err := labsource.Verify(filepath.Base(device))
	if err != nil {
		return result, err
	}
	reader := inventory.New(inventory.SystemHost{})
	var source inventory.Resource
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "disk" && r.CurrentPath == device {
			source = r
		}
	}
	if source.Identity.Key != key || !source.Identity.Reliable || source.Protected || (!existingVG && source.Filesystem != "") {
		return result, errors.New("fresh test source not eligible")
	}
	result["image"], result["source"] = image, source
	check := func(ctx context.Context) error {
		actual, err := labsource.Verify(filepath.Base(device))
		if err != nil || actual != key {
			return errors.New("native probe source changed")
		}
		return nil
	}
	s, err := (lvm.Native{Reader: reader}).Open(ctx, source, check)
	if err != nil {
		return result, err
	}
	defer s.Close()
	p := ownership.Pool{ID: "m05-3d0a-native", Source: ownership.Source{Key: key, Bytes: *source.Capacity.BlockBytes, Sector: "512"}, Tag: "quickstart.m05.3d0a.native", VGName: "qs_m05_3d0a_native", PoolName: "apps", State: "preparing"}
	if existingVG {
		snapshot := reader.Snapshot(ctx, true)
		for _, r := range snapshot.Resources {
			if r.Kind == "vg" && r.Name == p.VGName && len(r.Parents) == 1 && r.Parents[0] == source.ID && r.Details["vgTags"] == p.Tag {
				p.VGUUID = r.Identity.UUID
				p.PVUUID = source.Details["pvUUID"]
			}
			if r.Kind == "lv" || r.Kind == "thin-pool" {
				return result, errors.New("existing LV prevents initial pool probe")
			}
		}
		if p.PVUUID == "" || p.VGUUID == "" {
			return result, errors.New("existing probe VG/source/tag not verified")
		}
		result["existingPVUUID"], result["existingVGUUID"] = p.PVUUID, p.VGUUID
	} else {
		if err = s.CreatePV(ctx, p); err != nil {
			return result, err
		}
		result["pvCreated"] = true
		if err = s.CreateVG(ctx, p); err != nil {
			return result, err
		}
		result["vgCreated"] = true
	}
	if err = s.CreatePool(ctx, p, 512*1024*1024, 16*1024*1024, 64*1024); err != nil {
		return result, err
	}
	result["poolCreated"] = true
	if err = s.SetFullPolicy(ctx, p); err != nil {
		return result, err
	}
	result["errorWhenFullSet"] = true
	for _, spec := range []struct{ tool, fields, key string }{
		{"pvs", "pv_name,pv_uuid,vg_uuid,pv_size,pv_free,pv_tags", "pvs"},
		{"vgs", "vg_name,vg_uuid,vg_size,vg_free,vg_extent_size,vg_tags", "vgs"},
		{"lvs", "lv_name,lv_uuid,lv_path,vg_uuid,lv_attr,lv_size,segtype,pool_lv,data_percent,metadata_percent,chunk_size,discards,seg_monitor,lv_metadata_size,lv_health_status,origin,lv_role,lv_tags", "lvs"},
	} {
		args := []string{"--reportformat", "json", "--units", "b", "--nosuffix", "-o", spec.fields, "--devices", device, "--nohints"}
		if spec.tool == "lvs" {
			args = append(args, "-a")
		}
		raw, err := command(ctx, spec.tool, args...)
		if err != nil {
			return result, err
		}
		var parsed any
		if err = json.Unmarshal([]byte(raw), &parsed); err != nil {
			return result, err
		}
		result[spec.key] = parsed
	}
	result["inventoryAfter"] = reader.Snapshot(ctx, true)
	return result, nil
}
