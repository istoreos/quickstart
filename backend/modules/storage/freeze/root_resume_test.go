package freeze

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestRootPoolResumeBindsOnlyDirectExactThinPool(t *testing.T) {
	pool := ownership.Pool{VGUUID: strings.Repeat("a", 32), PoolUUID: strings.Repeat("b", 32)}
	wanted := "LVM-" + pool.VGUUID + pool.PoolUUID + "-tpool"
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/dm-2", nil, 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"exact", "foreign UUID", "public pool alias", "no dependency", "multiple dependencies", "bad device", "origin cycle", "read failure"} {
		t.Run(mode, func(t *testing.T) {
			readDir := func(path string) ([]os.DirEntry, error) {
				if path != "/sys/dev/block/253:4/slaves" {
					t.Fatalf("unexpected path %s", path)
				}
				if mode == "no dependency" {
					return nil, nil
				}
				if mode == "multiple dependencies" {
					return append(entries, entries...), nil
				}
				return entries, nil
			}
			readFile := func(path string) ([]byte, error) {
				if mode == "read failure" {
					return nil, fs.ErrPermission
				}
				switch path {
				case "/sys/class/block/dm-2/dm/uuid":
					uuid := wanted
					if mode == "foreign UUID" {
						uuid = "LVM-" + strings.Repeat("c", 64) + "-tpool"
					}
					if mode == "public pool alias" {
						uuid = strings.TrimSuffix(wanted, "-tpool") + "-pool"
					}
					return []byte(uuid + "\n"), nil
				case "/sys/class/block/dm-2/dev":
					if mode == "bad device" {
						return []byte("../other"), nil
					}
					if mode == "origin cycle" {
						return []byte("253:4"), nil
					}
					return []byte("253:2\n"), nil
				default:
					t.Fatalf("unexpected file %s", path)
					return nil, errors.New("unexpected read")
				}
			}
			device, uuid, err := rootPoolMapping("253:4", pool, readDir, readFile)
			if mode == "exact" {
				if err != nil || device != "253:2" || uuid != wanted {
					t.Fatal(device, uuid, err)
				}
			} else if err == nil {
				t.Fatal("unverified pool accepted", device, uuid)
			}
		})
	}
}

func TestRootResumeCannotBeCalledWithoutCanonicalOwnerAndHostLease(t *testing.T) {
	if err := ResumeRootOwned(context.Background(), "253:4", ownership.SandboxRoot{}); err == nil {
		t.Fatal("unowned resume admitted")
	}
}
