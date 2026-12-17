// Test VM only. This standalone observer is never part of the production
// backend/guard package. It appends one fixed fixture comment only after the
// expected original task is armed, then exits. No task or reboot is submitted.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const control = "/overlay/upper/etc/quickstart/storage"

type rootBinding struct {
	TaskID, FirmwareID, ObservedBootID, Phase string
	Pool                                      struct{ VGUUID string }
	Volume                                    struct{ UUID, FSUUID string }
}

func read(path string) []byte {
	b, e := os.ReadFile(path)
	if e != nil {
		panic(e)
	}
	return b
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func require(ok bool, why string) {
	if !ok {
		panic(why)
	}
}

func save(name string, value any) {
	raw, e := json.Marshal(value)
	if e != nil {
		panic(e)
	}
	f, e := os.OpenFile(filepath.Join(control, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		panic(e)
	}
	if _, e = f.Write(append(raw, '\n')); e != nil {
		panic(e)
	}
	if e = f.Sync(); e != nil {
		panic(e)
	}
	if e = f.Close(); e != nil {
		panic(e)
	}
	d, e := os.Open(control)
	if e != nil {
		panic(e)
	}
	defer d.Close()
	if e = d.Sync(); e != nil {
		panic(e)
	}
}

func mountID(fd uintptr) string {
	raw := string(read(fmt.Sprintf("/proc/self/fdinfo/%d", fd)))
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "mnt_id:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "mnt_id:"))
		}
	}
	panic("kernel mount ID unavailable")
}

func main() {
	boot := flag.String("boot", "", "exact original kernel boot")
	task := flag.String("task", "", "exact expected reset task")
	owner := flag.String("owner", "", "original enable task")
	lv := flag.String("lv", "", "original LV UUID")
	fs := flag.String("fs", "", "original filesystem UUID")
	fw := flag.String("firmware", "", "audited firmware ID")
	flag.Parse()
	defer func() {
		if e := recover(); e != nil {
			fmt.Fprintln(os.Stderr, "owned after-arm observer stopped:", e)
			os.Exit(1)
		}
	}()
	dig := regexp.MustCompile(`^[a-f0-9]{64}$`)
	require(os.Geteuid() == 0 && dig.MatchString(*task) && dig.MatchString(*owner) && dig.MatchString(*fw), "invalid owner/task")
	require(regexp.MustCompile(`^[a-f0-9-]{36}$`).MatchString(*boot) && regexp.MustCompile(`^[a-f0-9-]{36}$`).MatchString(*fs) && regexp.MustCompile(`^[A-Za-z0-9-]{38}$`).MatchString(*lv), "invalid boot or volume")
	fence := func() rootBinding {
		require(strings.TrimSpace(string(read("/sys/class/dmi/id/product_serial"))) == "QS-M4-CONFIG-20261201", "wrong dedicated VM")
		require(strings.TrimSpace(string(read("/sys/class/block/nvme0n1/device/serial"))) == "QS-M4-CONFIG-ROOT", "wrong dedicated source")
		require(strings.TrimSpace(string(read("/proc/sys/kernel/random/boot_id"))) == *boot, "boot changed")
		var root rootBinding
		require(json.Unmarshal(read("/overlay/upper/etc/quickstart/sandbox/root.json"), &root) == nil && root.TaskID == *owner && root.FirmwareID == *fw && root.Volume.UUID == *lv && root.Volume.FSUUID == *fs && root.Phase == "active" && root.ObservedBootID == *boot, "root binding changed")
		var marker struct{ LVUUID, FSUUID, VGUUID string }
		require(json.Unmarshal(read("/ext_overlay/.quickstart-root.json"), &marker) == nil && marker.LVUUID == *lv && marker.FSUUID == *fs && marker.VGUUID == root.Pool.VGUUID, "mounted root marker changed")
		return root
	}
	fence()
	_, e := os.Lstat(filepath.Join(control, "root-maintenance.json"))
	require(errors.Is(e, os.ErrNotExist), "maintenance already exists")
	fd, e := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if e != nil {
		panic(e)
	}
	defer syscall.Close(fd)
	_, e = syscall.InotifyAddWatch(fd, control, syscall.IN_MOVED_TO|syscall.IN_CLOSE_WRITE|syscall.IN_CREATE)
	if e != nil {
		panic(e)
	}
	save("qs-after-arm-ready.json", map[string]any{"bootId": *boot, "taskId": *task, "rootTaskId": *owner})
	go func() {
		time.Sleep(60 * time.Second)
		fmt.Fprintln(os.Stderr, "owned observer timeout; no replay")
		os.Exit(1)
	}()
	buf := make([]byte, 8192)
	for {
		if _, e := syscall.Read(fd, buf); e != nil {
			panic(e)
		}
		raw, e := os.ReadFile(filepath.Join(control, "root-maintenance.json"))
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			panic(e)
		}
		var intent struct {
			TaskID, Action, BeforeBootID, Phase string
			Root                                rootBinding
			Reset                               struct {
				Phase   string
				Binding struct {
					MountConfig struct {
						Version int
						SHA256  string
					}
				}
			}
		}
		require(json.Unmarshal(raw, &intent) == nil, "intent unreadable")
		if intent.Phase != "armed" {
			continue
		}
		current := fence()
		require(intent.Action == "reset" && intent.TaskID == *task && intent.BeforeBootID == *boot && intent.Root.TaskID == *owner && intent.Root.Volume.UUID == *lv && intent.Root.Volume.FSUUID == *fs && intent.Root.FirmwareID == *fw && intent.Reset.Phase == "requested" && intent.Reset.Binding.MountConfig.Version == 1 && dig.MatchString(intent.Reset.Binding.MountConfig.SHA256), "armed intent changed")
		mounts := string(read("/proc/self/mountinfo"))
		require(strings.Contains(mounts, "upperdir=/ext_overlay/upper,") && strings.Contains(mounts, "workdir=/ext_overlay/work"), "actual managed root unknown")
		root, e := os.Open("/")
		if e != nil {
			panic(e)
		}
		defer root.Close()
		fileFD, e := syscall.Open("/etc/config/fstab", syscall.O_RDWR|syscall.O_APPEND|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if e != nil {
			panic(e)
		}
		f := os.NewFile(uintptr(fileFD), "owned-test-fstab")
		defer f.Close()
		var st syscall.Stat_t
		require(syscall.Fstat(fileFD, &st) == nil && st.Uid == 0 && st.Mode&syscall.S_IFMT == syscall.S_IFREG && st.Mode&0022 == 0 && st.Size > 0 && st.Size <= 256*1024 && mountID(root.Fd()) == mountID(f.Fd()), "actual config untrusted")
		before, e := io.ReadAll(io.LimitReader(f, 256*1024+1))
		if e != nil {
			panic(e)
		}
		require(digest(before) == intent.Reset.Binding.MountConfig.SHA256, "signed profile changed before injection")
		var frozen any
		require(json.Unmarshal(raw, &frozen) == nil, "invalid intent copy")
		save("qs-after-arm-intent.json", frozen)
		comment := []byte("\n# qs-owned-after-arm-fault\n")
		if _, e = f.Write(comment); e != nil {
			panic(e)
		}
		if e = f.Sync(); e != nil {
			panic(e)
		}
		if _, e = f.Seek(0, 0); e != nil {
			panic(e)
		}
		after, e := io.ReadAll(io.LimitReader(f, 256*1024+1))
		if e != nil {
			panic(e)
		}
		require(bytes.Equal(after, append(before, comment...)), "fixture append did not read back")
		save("qs-after-arm-proof.json", map[string]any{"bootId": *boot, "taskId": *task, "rootTaskId": current.TaskID, "lvUuid": *lv, "fsUuid": *fs, "firmwareId": *fw, "beforeSHA256": digest(before), "afterSHA256": digest(after), "intentPhase": intent.Phase, "resetPhase": intent.Reset.Phase})
		fmt.Println("owned after-arm change recorded for original task", *task)
		return
	}
}
