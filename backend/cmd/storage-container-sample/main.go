// A local, network-free container fixture for native Docker migration tests.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	// A minimal PID 1 still needs to honour the runtime's graceful shutdown.
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, syscall.SIGPWR, syscall.SIGTERM, syscall.SIGINT)
	for _, path := range []string{"/root-sentinel", "/data/volume-sentinel"} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			panic(err)
		}
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err = os.WriteFile(path, []byte("quickstart-m06-3d0a-container-retained\n"), 0600); err != nil {
				panic(err)
			}
		}
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != "quickstart-m06-3d0a-container-retained\n" {
			panic("container sentinel mismatch")
		}
	}
	for {
		if err := os.WriteFile("/data/heartbeat", []byte(fmt.Sprint(time.Now().UnixNano())), 0600); err != nil {
			panic(err)
		}
		select {
		case <-shutdown:
			return
		case <-time.After(time.Second):
		}
	}
}
