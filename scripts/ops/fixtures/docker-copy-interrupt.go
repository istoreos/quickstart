// A lab-only observer. It never copies, formats, configures or starts services.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func text(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

func fence(boot string) error {
	if os.Geteuid() != 0 || text("/sys/class/dmi/id/product_serial") != "QS-M5-ROOTQUAL-20261203" || text("/proc/sys/kernel/random/boot_id") != boot {
		return errors.New("dedicated rootqual guest and exact boot required")
	}
	a := []string{text("/sys/class/block/nvme0n1/device/serial"), text("/sys/class/block/nvme1n1/device/serial")}
	sort.Strings(a)
	if a[0] != "QS-M5-ROOTQUAL-BATCH" || a[1] != "QS-M5-ROOTQUAL-UI" {
		return errors.New("original dedicated disks required")
	}
	return nil
}

func process(path string) (parent int, start string, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, "", err
	}
	end := bytes.LastIndexByte(raw, ')')
	if end < 0 {
		return 0, "", errors.New("process identity unavailable")
	}
	f := strings.Fields(string(raw[end+1:]))
	if len(f) < 20 {
		return 0, "", errors.New("process identity truncated")
	}
	parent, err = strconv.Atoi(f[1])
	if _, e := strconv.ParseUint(f[19], 10, 64); e != nil {
		return 0, "", e
	}
	return parent, f[19], err
}

func link(path string) string { s, _ := os.Readlink(path); return s }

func copyIntent(source, target string) bool {
	var state struct {
		Phase      string `json:"phase"`
		Parameters struct {
			Source struct {
				Path string `json:"path"`
			} `json:"source"`
			Target struct {
				Path string `json:"path"`
			} `json:"target"`
		} `json:"parameters"`
	}
	b, err := os.ReadFile("/etc/quickstart/storage/docker.json")
	return err == nil && json.Unmarshal(b, &state) == nil && state.Phase == "copying" && state.Parameters.Source.Path == source && state.Parameters.Target.Path == target
}

func run() error {
	boot := flag.String("boot", "", "exact owned kernel boot")
	source := flag.String("source", "", "original owned data-root")
	target := flag.String("target", "", "new owned data-root")
	stop := flag.String("stop-file", "", "owned local observer cancellation file")
	probe := flag.Bool("probe", false, "read-only timer and pidfd capability check")
	flag.Parse()
	pathPattern := regexp.MustCompile(`^/mnt/volume-[a-f0-9]{24}/docker$`)
	if !regexp.MustCompile(`^[a-f0-9-]{36}$`).MatchString(*boot) || !pathPattern.MatchString(*source) || !pathPattern.MatchString(*target) || *source == *target || !regexp.MustCompile(`^/tmp/qs-e1-copy-r[1-3]/stop$`).MatchString(*stop) {
		return errors.New("fixed lab paths and identities required")
	}
	if err := fence(*boot); err != nil {
		return err
	}
	if *probe {
		fd, err := unix.PidfdOpen(os.Getpid(), 0)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		if err := unix.PidfdSendSignal(fd, 0, nil, 0); err != nil {
			return err
		}
		start := time.Now()
		time.Sleep(20 * time.Millisecond)
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed-readonly-native-timer-and-pidfd", "elapsedMillis": time.Since(start).Milliseconds(), "signals": 0})
	}
	until := time.Now().Add(240 * time.Second)
	for time.Now().Before(until) {
		if _, err := os.Lstat(*stop); err == nil {
			return errors.New("observer cancelled without signalling")
		}
		first, err := os.Stat(filepath.Join(*target, "qs-e1-copy/000.bin"))
		_, last := os.Lstat(filepath.Join(*target, "qs-e1-copy/127.bin"))
		if err != nil || first.Size() != 2*1024*1024 || !os.IsNotExist(last) || !copyIntent(*source, *target) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			dir := filepath.Join("/proc", entry.Name())
			if text(dir+"/comm") != "rsync" || link(dir+"/exe") != "/usr/bin/rsync" {
				continue
			}
			argv, err := os.ReadFile(dir + "/cmdline")
			if err != nil || bytes.Contains(argv, []byte("--dry-run")) || bytes.Contains(argv, []byte("--server")) || !bytes.Contains(argv, []byte("--checksum")) {
				continue
			}
			parent, start, err := process(dir + "/stat")
			if err != nil {
				continue
			}
			owner := filepath.Join("/proc", strconv.Itoa(parent))
			if !strings.Contains(text(owner+"/cmdline"), "quickstart-docker-copy") || link(owner+"/fd/3") != *source || link(owner+"/fd/4") != *target {
				continue
			}
			fd, err := unix.PidfdOpen(pid, 0)
			if err != nil {
				continue
			}
			parentNow, startNow, err := process(dir + "/stat")
			if err != nil || parentNow != parent || startNow != start || fence(*boot) != nil || !copyIntent(*source, *target) || link(owner+"/fd/3") != *source || link(owner+"/fd/4") != *target {
				unix.Close(fd)
				continue
			}
			if err := unix.PidfdSendSignal(fd, unix.SIGSTOP, nil, 0); err != nil {
				unix.Close(fd)
				continue
			}
			err = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
			unix.Close(fd)
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"signal": "SIGKILL", "stopSignals": 1, "killSignals": 1, "pid": pid, "parentPid": parent, "startTicks": start, "firstLeafPresent": true, "lastLeafAbsent": true, "pidfd": true})
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("no matching partial original copy; no signal sent")
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
