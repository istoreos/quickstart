// storage-raid-lab never selects existing disks or edits the system mdadm config.
// This initial mode probes native mdadm/FD semantics on newly enrolled images.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"golang.org/x/sys/unix"
)

func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 || (os.Args[1] != "fd-probe" && os.Args[1] != "member-probe" && os.Args[1] != "create-pin-probe" && os.Args[1] != "member-alias-probe" && os.Args[1] != "handles-probe" && os.Args[1] != "cleanup-handles-probe" && os.Args[1] != "disk-session-probe" && os.Args[1] != "create-session-probe" && os.Args[1] != "member-session-probe" && os.Args[1] != "create-raid0-session-probe" && os.Args[1] != "create-jbod-session-probe" && os.Args[1] != "create-raid5-session-probe" && os.Args[1] != "create-raid6-session-probe" && os.Args[1] != "create-raid10-session-probe" && os.Args[1] != "cleanup-session-probe" && os.Args[1] != "filesystem-session-probe" && os.Args[1] != "delete-session-probe" && os.Args[1] != "facade-probe" && os.Args[1] != "autofix-facade-probe" && os.Args[1] != "facade-matrix-probe" && os.Args[1] != "fixture-sector-4096" && os.Args[1] != "fixture-sector-512" && os.Args[1] != "member-raid5-session-probe" && os.Args[1] != "grow-failure-facade-probe" && os.Args[1] != "inspect-cleanup-session-probe" && os.Args[1] != "prepare-reboot-probe" && os.Args[1] != "restore-reboot-fixtures" && os.Args[1] != "verify-reboot-probe" && os.Args[1] != "cleanup-reboot-probe" && os.Args[1] != "config-failure-matrix-probe" && os.Args[1] != "autofix-missing-member-probe") {
		fmt.Fprintln(os.Stderr, "root and explicit fd-probe required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var result map[string]any
	var err error
	if os.Args[1] == "autofix-missing-member-probe" {
		result, err = autofixMissingProbe(ctx)
	} else if os.Args[1] == "config-failure-matrix-probe" {
		cases := map[string]any{}
		for _, kind := range []string{"scan", "invalid-scan", "pending", "enable"} {
			current, caseErr := facadeFaultProbe(ctx, kind)
			cases[kind] = current
			if caseErr != nil {
				err = caseErr
				break
			}
		}
		result = map[string]any{"cases": cases, "status": "passed"}
		if err != nil {
			result["status"] = "failed"
		}
	} else if os.Args[1] == "prepare-reboot-probe" {
		result, err = facadeProbe(ctx, false, "raid1", true)
	} else if os.Args[1] == "restore-reboot-fixtures" {
		result, err = restoreRaidReboot(ctx)
	} else if os.Args[1] == "verify-reboot-probe" {
		result, err = verifyRaidReboot(ctx, false)
	} else if os.Args[1] == "cleanup-reboot-probe" {
		result, err = verifyRaidReboot(ctx, true)
	} else if os.Args[1] == "fixture-sector-4096" {
		result, err = fixtureSectors(ctx, 4096)
	} else if os.Args[1] == "fixture-sector-512" {
		result, err = fixtureSectors(ctx, 512)
	} else if os.Args[1] == "facade-matrix-probe" {
		cases := map[string]any{}
		for _, level := range []string{"raid0", "jbod", "raid1", "raid5", "raid6", "raid10"} {
			current, caseErr := facadeProbe(ctx, false, level, false)
			cases[level] = current
			if caseErr != nil {
				err = caseErr
				break
			}
		}
		result = map[string]any{"cases": cases, "status": "passed"}
		if err != nil {
			result["status"] = "failed"
		}
	} else if os.Args[1] == "facade-probe" || os.Args[1] == "autofix-facade-probe" {
		result, err = facadeProbe(ctx, os.Args[1] == "autofix-facade-probe", "raid1", false)
	} else if os.Args[1] == "filesystem-session-probe" || os.Args[1] == "delete-session-probe" {
		result, err = filesystemSessionProbe(ctx, os.Args[1] == "delete-session-probe")
	} else if os.Args[1] == "cleanup-session-probe" || os.Args[1] == "inspect-cleanup-session-probe" {
		reader := inventory.New(inventory.SystemHost{})
		array, readErr := readProbeArray(ctx, reader, "/dev/md124")
		if readErr != nil {
			err = readErr
		} else {
			members := []string{}
			snapshot := reader.Snapshot(ctx, true)
			for _, id := range array.Parents {
				if part, ok := snapshot.Resource(id); ok {
					members = append(members, part.CurrentPath)
				}
			}
			hash := ""
			if os.Args[1] == "inspect-cleanup-session-probe" {
				hash, err = probeArrayData(array, false)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
			}
			result, err = cleanupProbeArray(ctx, array, members)
			if result != nil && hash != "" {
				result["logicalHashBeforeCleanup"] = hash
				result["arrayBeforeCleanup"] = array
			}
		}
	} else if os.Args[1] == "member-session-probe" || os.Args[1] == "member-raid5-session-probe" || os.Args[1] == "grow-failure-facade-probe" {
		level := "raid1"
		if os.Args[1] == "member-raid5-session-probe" {
			level = "raid5"
		}
		result, err = memberSessionProbe(ctx, level, os.Args[1] == "grow-failure-facade-probe")
	} else if level, ok := map[string]string{"disk-session-probe": "", "create-session-probe": "1", "create-raid0-session-probe": "0", "create-jbod-session-probe": "linear", "create-raid5-session-probe": "5", "create-raid6-session-probe": "6", "create-raid10-session-probe": "10"}[os.Args[1]]; ok {
		result, err = diskSessionProbe(ctx, level)
	} else if os.Args[1] == "cleanup-handles-probe" {
		result, err = cleanupHandlesProbe(ctx)
	} else if os.Args[1] == "handles-probe" {
		result, err = handlesProbe(ctx)
	} else if os.Args[1] == "create-pin-probe" {
		result, err = createPinProbe(ctx)
	} else if os.Args[1] == "member-probe" || os.Args[1] == "member-alias-probe" {
		result, err = memberProbe(ctx, os.Args[1] == "member-alias-probe")
	} else {
		result, err = fdProbe(ctx)
	}
	if result != nil {
		if encodeErr := json.NewEncoder(os.Stdout).Encode(result); encodeErr != nil {
			fmt.Fprintln(os.Stderr, encodeErr)
			os.Exit(1)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, pins []*os.File, tool string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, tool, args...)
	command.ExtraFiles = append(command.ExtraFiles, pins...)
	raw, err := command.CombinedOutput()
	if err != nil {
		return string(raw), fmt.Errorf("%s: %w: %s", tool, err, strings.TrimSpace(string(raw)))
	}
	return strings.TrimSpace(string(raw)), nil
}
func configHash() (string, error) {
	raw, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func fdProbe(ctx context.Context) (map[string]any, error) {
	before, err := configHash()
	if err != nil {
		return nil, err
	}
	// Pick a fresh high index, excluding both saved configuration and kernel/dev
	// names. The preexisting configured md0 is not part of this experiment.
	config, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return nil, err
	}
	md := ""
	for number := 120; number < 240; number++ {
		candidate := fmt.Sprintf("/dev/md%d", number)
		if strings.Contains(string(config), candidate) {
			continue
		}
		_, devErr := os.Lstat(candidate)
		_, sysErr := os.Stat("/sys/class/block/" + filepath.Base(candidate))
		if os.IsNotExist(devErr) && os.IsNotExist(sysErr) {
			md = candidate
			break
		}
	}
	if md == "" {
		return nil, errors.New("no fresh lab MD index")
	}
	parents := []*os.File{}
	defer func() {
		for _, file := range parents {
			file.Close()
		}
	}()
	members := []string{}
	images := []string{}
	reader := inventory.New(inventory.SystemHost{})
	for number := 0; number < 2; number++ {
		image := filepath.Join(labsource.BaseDir, fmt.Sprintf("m04-3d0a-fd-probe-%d.img", number))
		file, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		// Nonzero old member content is deliberately real, rather than sparse zeros.
		_, err = io.CopyN(file, rand.Reader, 96*1024*1024)
		if err == nil {
			err = file.Sync()
		}
		file.Close()
		if err != nil {
			return nil, err
		}
		if err = labsource.Enroll(image); err != nil {
			return nil, err
		}
		device, err := run(ctx, nil, "losetup", "--find", "--show", "--partscan", image)
		if err != nil {
			return nil, err
		}
		if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
			return nil, errors.New("unexpected new loop path")
		}
		verified, err := labsource.Verify(filepath.Base(device))
		if err != nil {
			return nil, err
		}
		snapshot := reader.Snapshot(ctx, true)
		var source inventory.Resource
		for _, r := range snapshot.Resources {
			if r.CurrentPath == device && r.Kind == "disk" {
				source = r
			}
		}
		if !source.Identity.Reliable || source.Identity.Key != verified || source.Protected {
			return nil, errors.New("test source identity mismatch")
		}
		if _, err = run(ctx, nil, "parted", "--script", device, "mklabel", "gpt"); err != nil {
			return nil, err
		}
		if _, err = run(ctx, nil, "parted", "--script", device, "mkpart", "primary", "16MiB", "100%", "set", "1", "raid", "on"); err != nil {
			return nil, err
		}
		fd, err := unix.Open(device, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		parent := os.NewFile(uintptr(fd), device)
		parents = append(parents, parent)
		var stat unix.Stat_t
		if err = unix.Fstat(fd, &stat); err != nil {
			return nil, err
		}
		majorMinor := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
		if stat.Mode&unix.S_IFMT != unix.S_IFBLK || majorMinor != source.Details["majorMinor"] {
			return nil, errors.New("source handle mismatch")
		}
		if _, err = os.Stat(device + "p1"); err != nil {
			return nil, err
		}
		members = append(members, device+"p1")
		images = append(images, image)
	}
	createArgs := []string{"--create", md, "--run", "--quiet", "--homehost=any", "--raid-devices=2", "--level=1"}
	createArgs = append(createArgs, members...)
	createOut, err := run(ctx, parents, "mdadm", createArgs...)
	if err != nil {
		return nil, fmt.Errorf("parent-handle create probe: %w", err)
	}
	cleanup := func() {
		// Only stop this freshly created array if every current member belongs to
		// these two registered sources. Never scan-stop or restart the system service.
		slaves, e := os.ReadDir("/sys/class/block/" + filepath.Base(md) + "/slaves")
		if e != nil || len(slaves) != 2 {
			return
		}
		for _, slave := range slaves {
			found := false
			for _, member := range members {
				if filepath.Base(member) == slave.Name() {
					found = true
				}
			}
			if !found {
				return
			}
		}
		_, _ = run(ctx, parents, "mdadm", "--stop", md)
	}
	defer cleanup()
	uuid, err := os.ReadFile("/sys/class/block/" + filepath.Base(md) + "/md/uuid")
	if err != nil {
		return nil, err
	}
	detail, err := run(ctx, parents, "mdadm", "--detail", md)
	if err != nil {
		return nil, err
	}
	mdFD, err := unix.Open(md, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	mdFile := os.NewFile(uintptr(mdFD), md)
	defer mdFile.Close()
	// Native stop is expected to refuse an additional active-array descriptor.
	stopOut, stopErr := run(ctx, parents, "mdadm", "--stop", md)
	if stopErr == nil {
		return nil, errors.New("native stop unexpectedly accepted a held MD descriptor")
	}
	// Linux uapi linux/raid/md_u.h: STOP_ARRAY = _IO(MD_MAJOR=9, 0x32).
	// This is only a compatibility probe, not yet the production stop adapter.
	// A sole verified descriptor can issue the same ioctl without reopening it.
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(mdFD), uintptr(0x0932), 0)
	if errno != 0 {
		return nil, fmt.Errorf("bound STOP_ARRAY probe: %w", errno)
	}
	if err = mdFile.Close(); err != nil {
		return nil, err
	}
	mdstat, err := os.ReadFile("/proc/mdstat")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(mdstat), filepath.Base(md)+" : active") {
		return nil, errors.New("array remained active after bound stop")
	}
	for _, member := range members {
		if _, err = run(ctx, parents, "mdadm", "--zero-superblock", member); err != nil {
			return nil, err
		}
	}
	after, err := configHash()
	if err != nil {
		return nil, err
	}
	if before != after {
		return nil, errors.New("system mdadm configuration changed")
	}
	return map[string]any{"status": "passed", "scope": "native compatibility probe only, newly created root-enrolled image members; no system mdadm config/service changes", "array": md, "arrayUUID": strings.TrimSpace(string(uuid)), "images": images, "members": members, "parentDescriptorsHeldDuringCreate": true, "createOutput": createOut, "detailAfterCreate": detail, "nativeStopWhileHeldError": strings.TrimSpace(stopOut), "boundStopIoctl": "passed", "mdstatAfterStop": string(mdstat), "systemConfigHashBefore": before, "systemConfigHashAfter": after}, nil
}
