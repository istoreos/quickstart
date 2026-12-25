// Lab-only, bounded SIGUSR1 sampling of one pidfd-bound native Docker daemon.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func read(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }
func startTick(raw string) (string, error) {
	end := strings.LastIndexByte(raw, ')')
	if end < 0 {
		return "", errors.New("missing comm")
	}
	f := strings.Fields(raw[end+1:])
	if len(f) < 20 {
		return "", errors.New("truncated stat")
	}
	_, err := strconv.ParseUint(f[19], 10, 64)
	return f[19], err
}
func termFor(trace string, pid int) bool {
	for _, line := range strings.Split(trace, "\n") {
		if strings.Contains(line, "signal_generate: sig=15 ") && strings.Contains(line, " comm=dockerd pid="+strconv.Itoa(pid)+" grp=1 res=0") {
			return true
		}
	}
	return false
}
func run() error {
	boot := flag.String("boot", "", "exact dedicated boot")
	pid := flag.Int("pid", 0, "exact inspected dockerd PID")
	start := flag.String("start", "", "original proc start ticks")
	phase := flag.String("phase", "normal", "normal or interrupt migration stage")
	flag.Parse()
	if *phase != "normal" && *phase != "interrupt" {
		return errors.New("fixed migration stage required")
	}
	if *pid <= 1 || !regexp.MustCompile(`^[0-9]+$`).MatchString(*start) || !regexp.MustCompile(`^[a-f0-9-]{36}$`).MatchString(*boot) {
		return errors.New("process identity required")
	}
	base := "/proc/" + strconv.Itoa(*pid)
	fence := func() error {
		serials := []string{read("/sys/class/block/nvme0n1/device/serial"), read("/sys/class/block/nvme1n1/device/serial")}
		sort.Strings(serials)
		exe, _ := os.Readlink(base + "/exe")
		tick, err := startTick(read(base + "/stat"))
		if os.Geteuid() != 0 || read("/sys/class/dmi/id/product_serial") != "QS-M5-ROOTQUAL-20261203" || read("/proc/sys/kernel/random/boot_id") != *boot || serials[0] != "QS-M5-ROOTQUAL-BATCH" || serials[1] != "QS-M5-ROOTQUAL-UI" || exe != "/usr/bin/dockerd" || err != nil || tick != *start {
			return errors.New("original owned daemon identity changed")
		}
		return nil
	}
	if err := fence(); err != nil {
		return err
	}
	fd, err := unix.PidfdOpen(*pid, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	folder := "/tmp/qs-e1-stop-extra2"
	if *phase == "interrupt" {
		folder += "-interrupt"
	}
	if _, err = os.Lstat(folder + "/ready"); !os.IsNotExist(err) {
		return errors.New("original observer receipt exists")
	}
	traceRoot := "/sys/kernel/debug/tracing/instances/qs-e1-" + *phase + "-copy"
	if read(traceRoot+"/tracing_on") != "1" {
		return errors.New("new isolated trace instance required")
	}
	signals := 0
	sample := func() error {
		if err := fence(); err != nil {
			return err
		}
		if err := unix.PidfdSendSignal(fd, unix.SIGUSR1, nil, 0); err != nil {
			return err
		}
		signals++
		return nil
	}
	if err := sample(); err != nil {
		return err
	}
	if err := os.WriteFile(folder+"/ready", []byte("original-daemon-baseline-sampled\n"), 0600); err != nil {
		return err
	}
	status := "baseline-only-no-native-TERM"
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Lstat(folder + "/stop"); err == nil {
			break
		}
		trace, err := os.ReadFile(traceRoot + "/trace")
		if err != nil {
			return err
		}
		if termFor(string(trace), *pid) {
			time.Sleep(time.Second)
			if err := sample(); err != nil {
				status = "original-daemon-exited-before-post-TERM-sample"
			} else {
				status = "captured-original-daemon-baseline-and-post-TERM"
			}
			break
		}
		if _, err := os.Stat(base); os.IsNotExist(err) {
			status = "original-daemon-exited"
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": status, "pid": *pid, "startTicks": *start, "pidfd": true, "usr1Signals": signals, "stopSignals": 0, "killSignals": 0})
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
