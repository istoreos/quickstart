package service

import (
	"bytes"
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Execute the production command adapter through real child processes, with
// inert tools in an exclusive PATH. No real dd/parted/mkfs/umount can run.
func storageToolLab(t *testing.T) (string, context.Context, *[]string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	for _, tool := range []string{"dd", "parted", "mkfs.ext4", "umount", "uci"} {
		script := "#!/bin/sh\nprintf '%s\\n' '" + tool + "' >> '" + log + "'\n"
		if tool == "umount" {
			script += "exit 32\n"
		}
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	stages := []string{}
	ctx := lease.WithObserver(context.Background(), func(name string, run func() error) error { stages = append(stages, name); return run() })
	return log, ctx, &stages
}
func TestUnattachedNewPartitionReachesMkfsThroughRealProductionAdapter(t *testing.T) {
	log, ctx, stages := storageToolLab(t)
	original := readNasDisk
	defer func() { readNasDisk = original }()
	reads := 0
	readNasDisk = func(name string) (*models.NasDiskInfo, error) {
		reads++
		switch reads {
		case 1:
			return &models.NasDiskInfo{Name: "sdb", Path: "/dev/sdb"}, nil
		case 2:
			return &models.NasDiskInfo{Name: "sdb", Path: "/dev/sdb", Childrens: []*models.PartitionInfo{{Path: "/dev/sdb1", Name: "sdb1"}}}, nil
		default:
			return nil, errors.New("stop after mkfs; no mount is part of this test")
		}
	}
	_, err := NewDefaultNasDiskLifecycleService().InitDisk(ctx, NasDiskInitInput{Name: "sdb", Path: "/dev/sdb"})
	if err == nil {
		t.Fatal("fixture should stop after mkfs")
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "mkfs.ext4") || strings.Contains(string(raw), "umount") || len(*stages) < 3 {
		t.Fatal(string(raw), *stages)
	}
}
func TestSandboxProductionAdapterRetainsTaskObserver(t *testing.T) {
	log, ctx, stages := storageToolLab(t)
	adapter := defaultNasSandboxPartitionStore{}.WithContext(ctx)
	if err := adapter.Ext4Partition("/dev/synthetic-lab"); err != nil {
		t.Fatal(err)
	}
	if err := adapter.CommitFstab(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(raw), "mkfs.ext4") || !strings.Contains(string(raw), "uci") || len(*stages) != 2 {
		t.Fatal(string(raw), *stages, err)
	}
}

func TestRaidWriteFacadesRequireOriginalApprovalBeforeTools(t *testing.T) {
	log, ctx, stages := storageToolLab(t)
	for _, action := range []string{"create", "delete", "add", "remove", "recover"} {
		t.Run(action, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/raid/"+action+"/", bytes.NewBufferString(`{"path":"/dev/md999","mountPath":"/mnt/disk'; exit 79; #","members":["/dev/synthetic-member"],"devicePaths":["/dev/synthetic-a","/dev/synthetic-b"],"level":"raid1","memberPath":"/dev/synthetic-c"}`))
			var err error
			switch action {
			case "create":
				_, err = RaidPostCreate(ctx, request)
			case "delete":
				_, err = RaidPostDelete(ctx, request)
			case "add":
				_, err = RaidPostAdd(ctx, request)
			case "remove":
				_, err = RaidPostRemove(ctx, request)
			case "recover":
				_, err = RaidPostRecover(ctx, request)
			}
			if err == nil || !strings.Contains(err.Error(), "RAID_APPROVAL_REQUIRED") {
				t.Fatal(err)
			}
		})
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) || len(*stages) != 0 {
		t.Fatal("tools ran without original approval", err, *stages)
	}
}
