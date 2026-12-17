// Temporary K2 fault fixture. Reads only the new test LV; writes one blocker
// through an already-open empty test directory, never through a later mount.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
)

func main() {
	args := os.Args[1:]
	background := len(args) > 0 && args[0] == "--background"
	if background {
		args = args[1:]
	}
	if len(args) != 4 {
		panic("source, expected UUID, owned empty target, status path required")
	}
	source, uuid, target, status := args[0], args[1], args[2], args[3]
	if !strings.HasPrefix(source, "/dev/dm-") || filepath.Clean(source) != source || !strings.HasPrefix(target, "/mnt/qs-core-k2-") || filepath.Clean(target) != target || !strings.HasPrefix(status, "/tmp/qs-core-k2-") {
		panic("fixture outside explicit scope")
	}
	if background {
		log, err := os.OpenFile(filepath.Join(filepath.Dir(status), "watch.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			panic(err)
		}
		defer log.Close()
		input, err := os.Open("/dev/null")
		if err != nil {
			panic(err)
		}
		defer input.Close()
		command := exec.Command(os.Args[0], args...)
		command.Stdin = input
		command.Stdout = log
		command.Stderr = log
		command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err = command.Start(); err != nil {
			panic(err)
		}
		fmt.Println(command.Process.Pid)
		command.Process.Release()
		return
	}

	sourceFD, err := syscall.Open(source, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		panic(err)
	}
	file := os.NewFile(uintptr(sourceFD), source)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeDevice == 0 || info.Mode()&os.ModeCharDevice != 0 {
		panic("source is not the expected test block device")
	}
	dirFD, err := syscall.Open(target, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		panic(err)
	}
	dir := os.NewFile(uintptr(dirFD), target)
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil || len(entries) != 0 {
		panic("target must be an empty newly-owned directory")
	}
	state := map[string]any{"state": "watching", "source": source, "uuid": uuid, "target": target, "reads": 0, "scope": "new 128MiB test LV read-only; pinned target directory"}
	save := func() {
		raw, _ := json.Marshal(state)
		if err := os.WriteFile(status+".tmp", append(raw, '\n'), 0600); err != nil {
			panic(err)
		}
		if err := os.Rename(status+".tmp", status); err != nil {
			panic(err)
		}
	}
	save()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		state["reads"] = state["reads"].(int) + 1
		if _, err := ext4info.Read(file, 134217728, uuid); err == nil {
			fd, err := syscall.Openat(dirFD, "qs-core-k2-owned-blocker", syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
			if err != nil {
				state["state"] = "blocker-not-created"
				state["error"] = err.Error()
				save()
				os.Exit(1)
			}
			blocker := os.NewFile(uintptr(fd), "owned-blocker")
			_, err = fmt.Fprintln(blocker, "qs-core-k2-target-occupancy-fixture")
			if err == nil {
				err = blocker.Sync()
			}
			blocker.Close()
			if err != nil {
				panic(err)
			}
			state["state"] = "blocker-created-after-real-EXT4"
			save()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	state["state"] = "timeout-no-injection"
	save()
	os.Exit(1)
}
