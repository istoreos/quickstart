package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func createPinProbe(ctx context.Context) (map[string]any, error) {
	before, err := configHash()
	if err != nil {
		return nil, err
	}
	members, pins, err := memberFixtures(ctx, 2)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, file := range pins {
			file.Close()
		}
	}()
	for _, member := range members {
		fd, err := unix.Open(member, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		pins = append(pins, os.NewFile(uintptr(fd), member))
	}
	md := "/dev/md122"
	config, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(config), md) {
		return nil, errors.New("probe MD configured")
	}
	if _, err = os.Lstat(md); !os.IsNotExist(err) {
		return nil, errors.New("probe MD exists")
	}
	if _, err = os.Stat("/sys/class/block/md122"); !os.IsNotExist(err) {
		return nil, errors.New("probe MD kernel slot exists")
	}
	output, createErr := run(ctx, pins, "mdadm", "--create", md, "--run", "--quiet", "--homehost=any", "--raid-devices=2", "--level=1", members[0], members[1])
	result := map[string]any{"scope": "native create compatibility with held physical parents and exact member partition descriptors; task-owned images only", "createSucceeded": createErr == nil, "createOutput": output, "members": members}
	if createErr != nil {
		result["createError"] = createErr.Error()
	}
	if _, err = os.Stat("/sys/class/block/md122/md/uuid"); err == nil {
		slaves, err := os.ReadDir("/sys/class/block/md122/slaves")
		if err != nil || len(slaves) != 2 {
			return nil, errors.New("probe MD members not verified")
		}
		for _, slave := range slaves {
			if "/dev/"+slave.Name() != members[0] && "/dev/"+slave.Name() != members[1] {
				return nil, errors.New("unexpected member, do not stop")
			}
		}
		fd, err := unix.Open(md, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(0x0932), 0)
		unix.Close(fd)
		if errno != 0 {
			return nil, fmt.Errorf("probe bound stop: %w", errno)
		}
	}
	// Close only exact member pins before exclusive metadata cleanup, preserving
	// parent pins throughout; never use a system-wide stop or service restart.
	for _, file := range pins[2:] {
		file.Close()
	}
	for _, member := range members {
		if _, err = run(ctx, pins[:2], "mdadm", "--examine", member); err == nil {
			if _, err = run(ctx, pins[:2], "mdadm", "--zero-superblock", member); err != nil {
				return nil, err
			}
		}
	}
	after, err := configHash()
	if err != nil || after != before {
		return nil, errors.New("system config changed")
	}
	result["systemConfigHashBefore"] = before
	result["systemConfigHashAfter"] = after
	return result, nil
}
