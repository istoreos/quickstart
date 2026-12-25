package service

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/digineo/go-uci"
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
)

const mdConfigUUID1 = "11111111:22222222:33333333:44444444"
const mdConfigUUID2 = "aaaaaaaa:bbbbbbbb:cccccccc:dddddddd"

func mdConfigFixture(t *testing.T) (raidMdadmConfigStore, []byte) {
	t.Helper()
	dir := t.TempDir()
	raw := []byte("config mdadm 'settings'\n option email 'root@example.invalid'\n list devices '/dev/disk/by-id/example'\nconfig array 'keep_inactive'\n option device '/dev/md0'\n option uuid '" + mdConfigUUID1 + "'\n option custom 'retain this option'\n")
	if err := os.WriteFile(filepath.Join(dir, "mdadm"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return raidMdadmConfigStore{dir: dir}, raw
}
func mdConfigTree(t *testing.T, store raidMdadmConfigStore) uci.Tree {
	t.Helper()
	tree := uci.NewTree(store.dir)
	if err := tree.LoadConfig("mdadm", true); err != nil {
		t.Fatal(err)
	}
	return tree
}
func TestMdadmAtomicUpdatePreservesInactiveArraysAndUnrelatedOptions(t *testing.T) {
	store, _ := mdConfigFixture(t)
	if err := store.Update(context.Background(), []mdadmconfig.Array{{Device: "/dev/md1", UUID: mdConfigUUID2}}, ""); err != nil {
		t.Fatal(err)
	}
	tree := mdConfigTree(t, store)
	for _, item := range []struct{ section, option, want string }{{"settings", "email", "root@example.invalid"}, {"settings", "devices", "/dev/disk/by-id/example"}, {"keep_inactive", "device", "/dev/md0"}, {"keep_inactive", "custom", "retain this option"}} {
		value, ok := tree.GetLast("mdadm", item.section, item.option)
		if !ok || value != item.want {
			t.Fatal(item, value)
		}
	}
	arrays, err := store.Current(context.Background())
	if err != nil || len(arrays) != 2 {
		t.Fatal(arrays, err)
	}
	info, err := os.Stat(filepath.Join(store.dir, "mdadm"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
}
func TestMdadmUpdateChangesOnlyConfirmedUUIDAndKeepsItsOptions(t *testing.T) {
	store, _ := mdConfigFixture(t)
	if err := store.Update(context.Background(), []mdadmconfig.Array{{Device: "/dev/md2", UUID: mdConfigUUID1}, {Device: "/dev/md1", UUID: mdConfigUUID2}}, ""); err != nil {
		t.Fatal(err)
	}
	tree := mdConfigTree(t, store)
	if value, _ := tree.GetLast("mdadm", "keep_inactive", "device"); value != "/dev/md2" {
		t.Fatal(value)
	}
	if value, _ := tree.GetLast("mdadm", "keep_inactive", "custom"); value != "retain this option" {
		t.Fatal(value)
	}
	if err := store.Update(context.Background(), nil, mdConfigUUID2); err != nil {
		t.Fatal(err)
	}
	arrays, err := store.Current(context.Background())
	if err != nil || len(arrays) != 1 || arrays[0].UUID != mdConfigUUID1 {
		t.Fatal(arrays, err)
	}
}
func TestMdadmRejectedChangesLeaveOriginalBytesUntouched(t *testing.T) {
	for _, change := range []string{"invalid uuid", "physical output", "conflicting path", "remove active", "symlink"} {
		t.Run(change, func(t *testing.T) {
			store, original := mdConfigFixture(t)
			upserts := []mdadmconfig.Array{{Device: "/dev/md1", UUID: mdConfigUUID2}}
			removed := ""
			switch change {
			case "invalid uuid":
				upserts[0].UUID = "invalid"
			case "physical output":
				upserts[0].Device = "/dev/sda"
			case "conflicting path":
				upserts[0].Device = "/dev/md0"
			case "remove active":
				removed = mdConfigUUID2
			case "symlink":
				originalPath := filepath.Join(store.dir, "mdadm-original")
				if err := os.Rename(filepath.Join(store.dir, "mdadm"), originalPath); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(originalPath, filepath.Join(store.dir, "mdadm")); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.Update(context.Background(), upserts, removed); err == nil {
				t.Fatal("unsafe update accepted")
			}
			after, err := os.ReadFile(filepath.Join(store.dir, "mdadm"))
			if err != nil || !bytes.Equal(after, original) {
				t.Fatal(string(after), err)
			}
		})
	}
}

func TestMemberDiscoveryDoesNotConfusePARTUUIDWithArrayUUID(t *testing.T) {
	out, err := raidMemberUUIDs(`/dev/loop1p1: UUID="11111111-2222-2222-3333-333344444444" PARTUUID="aaaaaaaa-bbbb-bbbb-cccc-ccccdddddddd" TYPE="linux_raid_member"`)
	if err != nil || out != mdConfigUUID1 {
		t.Fatal(out, err)
	}
	if _, err = raidMemberUUIDs(`/dev/loop1p1: PARTUUID="aaaaaaaa-bbbb-bbbb-cccc-ccccdddddddd" TYPE="linux_raid_member"`); err == nil {
		t.Fatal("partition UUID masqueraded as MD array UUID")
	}
}
