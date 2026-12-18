// A tiny self-verifying image payload for the disposable Docker migration VM.
// It creates its own container layer's files once, then only verifies them.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func main() {
	if e := verify(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	if os.Getenv("QS_M4_KEEP_RUNNING") == "owned-test-container" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
		defer stop()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if e := verify(); e != nil {
					fmt.Fprintln(os.Stderr, e)
					os.Exit(1)
				}
			}
		}
	}
}
func verify() error {
	if os.Getenv("QS_M3_FIXTURE") != "owned-test-container" {
		return errors.New("explicit disposable container marker required")
	}
	if _, e := os.Stat("/.dockerenv"); e != nil {
		return errors.New("Docker container required")
	}
	const data = "QuickStart M3 isolated Docker migration\n"
	const path = "/state/a"
	if _, e := os.Stat(path); os.IsNotExist(e) {
		if e = os.Mkdir("/state", 0750); e != nil {
			return e
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
		if e != nil {
			return e
		}
		_, e = f.WriteString(data)
		if e == nil {
			e = f.Sync()
		}
		f.Close()
		if e != nil {
			return e
		}
		if e = os.Chown(path, 1234, 2345); e != nil {
			return e
		}
		if e = os.Chmod(path, 0640); e != nil {
			return e
		}
		if e = os.Link(path, "/state/b"); e != nil {
			return e
		}
		if e = os.Symlink("a", "/state/c"); e != nil {
			return e
		}
		if e = unix.Setxattr(path, "user.quickstart_m3", []byte("preserve-metadata"), 0); e != nil {
			return e
		}
	} else if e != nil {
		return e
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	if string(b) != data {
		return errors.New("fixture contents changed")
	}
	var a, linked unix.Stat_t
	if e = unix.Stat(path, &a); e != nil {
		return e
	}
	if e = unix.Stat("/state/b", &linked); e != nil {
		return e
	}
	if a.Uid != 1234 || a.Gid != 2345 || a.Mode&0777 != 0640 || a.Nlink != 2 || a.Ino != linked.Ino || a.Dev != linked.Dev {
		return errors.New("fixture ownership/mode/hardlink changed")
	}
	if target, e := os.Readlink("/state/c"); e != nil || target != "a" {
		return errors.New("fixture symbolic link changed")
	}
	x := make([]byte, 128)
	n, e := unix.Getxattr(path, "user.quickstart_m3", x)
	if e != nil || string(x[:n]) != "preserve-metadata" {
		return errors.New("fixture xattr changed")
	}
	fmt.Printf("QS_M3_DOCKER_FIXTURE_OK %x\n", sha256.Sum256(b))
	return nil
}
