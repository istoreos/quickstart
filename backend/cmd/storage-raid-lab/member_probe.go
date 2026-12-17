package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"golang.org/x/sys/unix"
)

// All fixtures have a fixed task-owned prefix and a root enrollment, and must
// have no mounts/holders before reuse. No caller can supply an arbitrary path.
func memberFixtures(ctx context.Context, count int) ([]string, []*os.File, error) {
	members := []string{}
	pins := []*os.File{}
	fail := func(err error) ([]string, []*os.File, error) {
		for _, pin := range pins {
			pin.Close()
		}
		return nil, nil, err
	}
	for number := 0; number < count; number++ {
		image := filepath.Join(labsource.BaseDir, fmt.Sprintf("m04-3d0a-members-%d.img", number))
		file, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err == nil {
			_, err = io.CopyN(file, rand.Reader, 96*1024*1024)
			if err == nil {
				err = file.Sync()
			}
			file.Close()
			if err != nil {
				return fail(err)
			}
			if err = labsource.Enroll(image); err != nil {
				return fail(err)
			}
		} else if !os.IsExist(err) {
			return fail(err)
		}
		attached, err := run(ctx, nil, "losetup", "-j", image)
		if err != nil {
			return fail(err)
		}
		device := ""
		if attached != "" {
			lines := strings.Split(attached, "\n")
			if len(lines) != 1 {
				return fail(errors.New("fixture has multiple loop mappings"))
			}
			device = strings.SplitN(lines[0], ":", 2)[0]
		} else {
			device, err = run(ctx, nil, "losetup", "--find", "--show", "--partscan", image)
			if err != nil {
				return fail(err)
			}
		}
		if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
			return fail(errors.New("unexpected loop fixture"))
		}
		identity, err := labsource.Verify(filepath.Base(device))
		if err != nil {
			return fail(err)
		}
		snapshot := inventory.New(inventory.SystemHost{}).Snapshot(ctx, true)
		var parent inventory.Resource
		for _, r := range snapshot.Resources {
			if r.Kind == "disk" && r.CurrentPath == device {
				parent = r
			}
		}
		if !parent.Identity.Reliable || parent.Identity.Key != identity || parent.Protected {
			return fail(errors.New("fixture identity not trusted"))
		}
		for _, r := range snapshot.Resources {
			if r.CurrentPath == device || strings.HasPrefix(r.CurrentPath, device+"p") {
				if r.Protected || len(r.Mounts) > 0 || len(r.Consumers) > 0 {
					return fail(fmt.Errorf("fixture busy: %s", r.CurrentPath))
				}
			}
		}
		fd, err := unix.Open(device, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return fail(err)
		}
		pins = append(pins, os.NewFile(uintptr(fd), device))
		validExisting := false
		emptyTable := false
		sector, sectorErr := strconv.ParseUint(parent.Details["logicalSectorBytes"], 10, 64)
		if sectorErr == nil && parent.Capacity.BlockBytes != nil {
			size, sizeErr := strconv.ParseUint(*parent.Capacity.BlockBytes, 10, 64)
			if sizeErr == nil {
				if table, tableErr := ext4.ReadGPTFrom(pins[len(pins)-1], sector, size); tableErr == nil {
					emptyTable = bytes.Equal(table.Entries, make([]byte, len(table.Entries)))
					part, partErr := raidexec.SelectPartition(snapshot, parent, table)
					validExisting = partErr == nil && part == device+"p1"
				}
			}
		}
		if !validExisting {
			if !emptyTable {
				if _, err = run(ctx, pins, "parted", "--script", device, "mklabel", "gpt"); err != nil {
					return fail(err)
				}
			}
			if _, err = run(ctx, pins, "parted", "--script", device, "mkpart", "primary", "16MiB", "100%", "set", "1", "raid", "on"); err != nil {
				return fail(err)
			}
			if _, err = run(ctx, pins, "partprobe", device); err != nil {
				return fail(err)
			}
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err = os.Stat(device + "p1"); err == nil {
				break
			}
			if time.Now().After(deadline) {
				return fail(err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		members = append(members, device+"p1")
	}
	return members, pins, nil
}
func memberProbe(ctx context.Context, aliases bool) (map[string]any, error) {
	before, err := configHash()
	if err != nil {
		return nil, err
	}
	members, pins, err := memberFixtures(ctx, 3)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, p := range pins {
			p.Close()
		}
	}()
	md := "/dev/md121"
	config, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(config), md) {
		return nil, errors.New("lab MD path is configured")
	}
	if _, err = os.Lstat(md); !os.IsNotExist(err) {
		return nil, errors.New("lab MD path already exists")
	}
	if _, err = os.Stat("/sys/class/block/md121"); !os.IsNotExist(err) {
		return nil, errors.New("lab MD path is in use")
	}
	if _, err = run(ctx, pins, "mdadm", "--create", md, "--run", "--quiet", "--homehost=any", "--raid-devices=2", "--level=1", members[0], members[1]); err != nil {
		return nil, err
	}
	mdFD, err := unix.Open(md, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	mdFile := os.NewFile(uintptr(mdFD), md)
	defer mdFile.Close()
	pinsWithMD := append(append([]*os.File{}, pins...), mdFile)
	memberFD, err := unix.Open(members[2], unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	memberFile := os.NewFile(uintptr(memberFD), members[2])
	defer memberFile.Close()
	pinsWithMD = append(pinsWithMD, memberFile)
	mdOperand := md
	memberOperand := members[2]
	if aliases {
		dir, err := os.MkdirTemp("/dev", "quickstart-raid-probe-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		if err = os.Mkdir("/dev/md", 0755); err != nil && !os.IsExist(err) {
			return nil, err
		}
		info, err := os.Lstat("/dev/md")
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("untrusted MD alias directory")
		}
		mdOperand = filepath.Join("/dev/md", "quickstart_"+strings.TrimPrefix(filepath.Base(dir), "quickstart-raid-probe-"))
		defer os.Remove(mdOperand)
		memberOperand = filepath.Join(dir, "member")
		if err = os.Link(md, mdOperand); err != nil {
			return nil, err
		}
		if err = os.Link(members[2], memberOperand); err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		action, err := os.ReadFile("/sys/class/block/md121/md/sync_action")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(string(action)) == "idle" {
			break
		}
		if time.Now().After(deadline) {
			return nil, errors.New("probe initialization deadline")
		}
		time.Sleep(100 * time.Millisecond)
	}
	results := map[string]any{}
	for _, operation := range []struct {
		name string
		args []string
	}{
		{"add", []string{"--add", mdOperand, memberOperand}},
		{"grow", []string{"--grow", mdOperand, "--raid-devices=3"}},
		{"fail", []string{"--manage", mdOperand, "--fail", memberOperand}},
		{"remove", []string{"--manage", mdOperand, "--remove", memberOperand}},
		{"recover", []string{"--add", mdOperand, memberOperand}},
	} {
		out, err := run(ctx, pinsWithMD, "mdadm", operation.args...)
		results[operation.name] = map[string]any{"output": out, "succeeded": err == nil}
		if err != nil {
			results[operation.name].(map[string]any)["error"] = err.Error()
		}
	}
	detail, _ := run(ctx, pinsWithMD, "mdadm", "--detail", md)
	// This experiment is restricted to the current x86_64 test VM, not a
	// portable production ioctl constant. Stop through the same verified FD.
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(mdFD), uintptr(0x0932), 0)
	if errno != 0 {
		return nil, fmt.Errorf("probe stop: %w", errno)
	}
	mdFile.Close()
	memberFile.Close()
	for _, member := range members {
		if _, err = run(ctx, pins, "mdadm", "--zero-superblock", member); err != nil {
			return nil, err
		}
	}
	after, err := configHash()
	if err != nil || after != before {
		return nil, errors.New("system config changed during probe")
	}
	return map[string]any{"scope": "native held-parent/held-MD compatibility probe only, task-owned root-enrolled images", "members": members, "results": results, "detail": detail, "systemConfigHashBefore": before, "systemConfigHashAfter": after}, nil
}
