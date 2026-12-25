// Command storage-guest-loop-policy-i25 checks the firmware policy on one
// disposable, read-only and auto-clearing Quickstart guest loop.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func main() {
	if os.Geteuid() != 0 || len(os.Args) != 1 {
		os.Exit(2)
	}
	if err := probe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("OWNED_GUEST_LOOP_SKIPPED")
}

func probe() error {
	image := "/tmp/quickstart-guest-policy-r7.img"
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(image)
	if err = f.Truncate(32 << 20); err != nil {
		f.Close()
		return err
	}
	f.Close()
	raw, err := os.Open(image)
	if err != nil {
		return err
	}
	defer raw.Close()
	control, err := unix.Open("/dev/loop-control", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(control)
	n, err := unix.IoctlRetInt(control, unix.LOOP_CTL_GET_FREE)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("loop%d", n)
	path := filepath.Join("/dev", name)
	if _, err = os.Stat(path); os.IsNotExist(err) {
		if err = unix.Mknod(path, unix.S_IFBLK|0600, int(unix.Mkdev(7, uint32(n)))); err != nil {
			return err
		}
		defer os.Remove(path)
	} else if err != nil {
		return err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	config := unix.LoopConfig{Fd: uint32(raw.Fd()), Info: unix.LoopInfo64{Flags: unix.LO_FLAGS_READ_ONLY | unix.LO_FLAGS_AUTOCLEAR}}
	copy(config.Info.File_name[:], "quickstart-guest-0123456789abcdef0123456789abcdef")
	if err = unix.IoctlLoopConfigure(fd, &config); err != nil {
		return err
	}
	cmd := exec.Command("/usr/libexec/block-hotplug-policy", "block")
	cmd.Env = append(os.Environ(), "ACTION=add", "DEVNAME="+name)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("guest loop policy: %w: %s", err, out)
	}
	return nil
}
