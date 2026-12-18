package main

// Real Linux kernel qualification for a filesystem retained by a mount
// namespace after its last process exits. Always creates its own enrolled disk.
import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"golang.org/x/sys/unix"
)

func namespaceChild() {
	if os.Geteuid() != 0 || len(os.Args) != 4 || !strings.HasPrefix(os.Args[2], "/dev/loop") || !strings.HasPrefix(os.Args[3], "/mnt/quickstart-ds05-ns-") {
		must(fmt.Errorf("invalid isolated namespace fixture"))
	}
	must(unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""))
	must(unix.Mount(os.Args[2], os.Args[3], "ext4", 0, ""))
	fmt.Println("mounted")
	var end [1]byte
	_, _ = os.Stdin.Read(end[:])
}
func namespaceLab() {
	if os.Geteuid() != 0 {
		must(fmt.Errorf("root required"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	name := "ds05-ns-" + time.Now().UTC().Format("20060102T150405")
	must(os.MkdirAll(labsource.BaseDir, 0700))
	path := filepath.Join(labsource.BaseDir, name+".img")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	must(e)
	must(f.Truncate(64 * 1024 * 1024))
	must(f.Close())
	must(labsource.Enroll(path))
	device := command(ctx, "losetup", "--find", "--show", "--partscan", path)
	command(ctx, "parted", "--script", device, "mklabel", "gpt", "mkpart", "probe", "ext4", "1MiB", "33MiB")
	part := device + "p1"
	command(ctx, "mkfs.ext4", "-F", part)
	mountDir := "/mnt/quickstart-" + name
	must(os.Mkdir(mountDir, 0755))
	pin := "/tmp/quickstart-" + name + ".ns"
	p, e := os.OpenFile(pin, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(e)
	must(p.Close())
	self, e := os.Executable()
	must(e)
	child := exec.CommandContext(ctx, self, "namespace-child", part, mountDir)
	child.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNS}
	child.Stderr = os.Stderr
	input, e := child.StdinPipe()
	must(e)
	output, e := child.StdoutPipe()
	must(e)
	must(child.Start())
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() || scanner.Text() != "mounted" {
		must(fmt.Errorf("namespace child did not mount"))
	}
	reader := inventory.New(inventory.SystemHost{})
	var block inventory.Resource
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "partition" && r.CurrentPath == part {
			block = r
		}
	}
	if block.ID == "" {
		must(fmt.Errorf("own namespace fixture missing"))
	}
	activeErr := (ext4.System{}).CheckIdle(ctx, []inventory.Resource{block}, false)
	if activeErr == nil || !strings.Contains(activeErr.Error(), "NAMESPACE_MOUNTED") {
		must(fmt.Errorf("active namespace bypass: %v", activeErr))
	}
	must(unix.Mount(fmt.Sprintf("/proc/%d/ns/mnt", child.Process.Pid), pin, "", unix.MS_BIND, ""))
	_, e = input.Write([]byte{1})
	must(e)
	must(input.Close())
	must(child.Wait())
	pinnedErr := (ext4.System{}).CheckIdle(ctx, []inventory.Resource{block}, false)
	if pinnedErr == nil || !strings.Contains(pinnedErr.Error(), "KERNEL_USE_UNVERIFIED") {
		must(fmt.Errorf("pinned namespace bypass: %v", pinnedErr))
	}
	// Qualify the exact pinned-descriptor CLI behavior used in production.
	// A single -F must retain mke2fs' own busy-device protection.
	uuidBefore := command(ctx, "blkid", "-s", "UUID", "-o", "value", part)
	descriptor, err := os.OpenFile(part, os.O_RDWR, 0)
	must(err)
	mkfs := exec.CommandContext(ctx, "mkfs.ext4", "-F", "/proc/self/fd/3")
	mkfs.ExtraFiles = []*os.File{descriptor}
	rejected, mkfsErr := mkfs.CombinedOutput()
	must(descriptor.Close())
	if mkfsErr == nil || !strings.Contains(string(rejected), "in use") {
		must(fmt.Errorf("native mkfs busy check bypassed: %v %s", mkfsErr, rejected))
	}
	if command(ctx, "blkid", "-s", "UUID", "-o", "value", part) != uuidBefore {
		must(fmt.Errorf("mounted filesystem UUID changed"))
	}
	must(unix.Unmount(pin, 0))
	must(os.Remove(pin))
	must(os.Remove(mountDir))
	must((ext4.System{}).CheckIdle(ctx, []inventory.Resource{block}, false))
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed", "device": device, "image": path, "activeNamespaceBlocked": activeErr.Error(), "pinnedNamespaceBlocked": pinnedErr.Error(), "nativeMkfsPinnedDescriptor": "refused busy filesystem, UUID unchanged", "afterNamespaceReleased": "idle"}))
}
