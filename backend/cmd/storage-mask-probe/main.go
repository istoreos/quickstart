// storage-mask-probe exercises the temporary hotplug mask on a disposable
// block device. It is a test helper and is not installed with Quickstart.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "hotplug-mask-watch" {
		os.Exit(hotplug.RunMaskWatcher())
	}
	if len(os.Args) == 2 && os.Args[1] == "recover" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := hotplug.RecoverMask(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("MASK_RECOVERED")
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "multi" {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := hotplug.RunMaskedParents(ctx, hotplug.Native{}, os.Args[2:4], func(context.Context) error {
			var journal struct {
				Parents []string `json:"parents"`
				Armed   bool     `json:"armed"`
			}
			raw, err := os.ReadFile("/run/quickstart/hotplug-mask.json")
			if err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &journal); err != nil {
				return err
			}
			if !journal.Armed || len(journal.Parents) != 2 || journal.Parents[0] != os.Args[2] || journal.Parents[1] != os.Args[3] {
				return fmt.Errorf("multi-device recovery journal invalid: %v", journal.Parents)
			}
			if _, err := os.Stat(filepath.Join(hotplug.MaskPath, "00-quickstart-mask-fence")); err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(hotplug.MaskPath, "10-mount")); !os.IsNotExist(err) {
				return fmt.Errorf("original script visible while masked: %v", err)
			}
			return nil
		})
		if err == nil {
			_, err = os.Stat(filepath.Join(hotplug.MaskPath, "10-mount"))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("MASK_MULTI_RESTORED")
		return
	}
	if len(os.Args) != 2 && (len(os.Args) != 3 || os.Args[2] != "crash" && os.Args[2] != "crash-child") {
		fmt.Fprintln(os.Stderr, "usage: storage-mask-probe BLOCK_NAME [crash|crash-child] | multi BLOCK_NAME BLOCK_NAME")
		os.Exit(2)
	}
	parent := os.Args[1]
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	guarded, mask, err := hotplug.BeginMask(ctx, parent)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err = os.Stat(filepath.Join(hotplug.MaskPath, "00-quickstart-mask-fence")); err != nil {
		fmt.Fprintln(os.Stderr, "temporary fence not visible:", err)
		os.Exit(1)
	}
	if _, err = os.Stat(filepath.Join(hotplug.MaskPath, "10-mount")); !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "original script visible while masked:", err)
		os.Exit(1)
	}
	if len(os.Args) == 3 {
		if os.Args[2] == "crash-child" {
			cmd := exec.Command("sleep", "4")
			lease.Attach(guarded, cmd)
			if err := cmd.Start(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		fmt.Println("MASKED_CRASH")
		os.Exit(42)
	}
	if err = mask.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err = os.Stat(filepath.Join(hotplug.MaskPath, "10-mount")); err != nil {
		fmt.Fprintln(os.Stderr, "original script not restored:", err)
		os.Exit(1)
	}
	fmt.Println("MASK_RESTORED")
}
