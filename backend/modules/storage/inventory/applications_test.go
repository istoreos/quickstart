package inventory

import (
	"context"
	"testing"
)

func TestApplicationPathsAreWhitelistedAndMapToActualMount(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"one","fstype":"ext4","uuid":"fs1"}]}`)
	h.files["/proc/self/mountinfo"] = "35 1 8:16 / /mnt/data rw - ext4 /dev/sdb rw\n"
	h.outputs["uci"] = "package dockerd\nconfig globals 'globals'\n option data_root '/mnt/data/docker'\n option password 'secret-must-not-survive'\npackage unrelated\n option multiline 'first line\nsecond line'\npackage samba4\nconfig sambashare\n option path '/mnt/data/shared files'\n"
	s := New(h).Snapshot(context.Background(), true)
	r := resource(t, s, "/dev/sdb", "disk")
	count := 0
	for _, c := range r.Consumers {
		if len(c.ID) > 4 && c.ID[:4] == "app:" {
			count++
		}
	}
	if count != 2 || sourceState(s, "applications") != Fresh {
		t.Fatal(r.Consumers, s.Sources)
	}
	h.outputs["uci"] = "package dockerd\n option data_root '/mnt/data/unclosed"
	invalid := New(h).Snapshot(context.Background(), true)
	if sourceState(invalid, "applications") != Unavailable {
		t.Fatal("partial app configuration trusted")
	}
}

func TestActualQuickstartAndQbittorrentFieldNames(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"one","fstype":"ext4","uuid":"fs1"}]}`)
	h.files["/proc/self/mountinfo"] = "35 1 8:16 / /mnt/data rw - ext4 /dev/sdb rw\n"
	h.outputs["uci"] = "package quickstart\n option main_dir '/mnt/data/home'\n option conf_dir '/mnt/data/configs'\n option pub_dir '/mnt/data/public'\n option dl_dir '/mnt/data/downloads'\n option tmp_dir '/mnt/data/cache'\npackage qbittorrent\n option SavePath '/mnt/data/qbit'\n option profile '/mnt/data/profile'\n"
	s := New(h).Snapshot(context.Background(), true)
	r := resource(t, s, "/dev/sdb", "disk")
	count := 0
	for _, c := range r.Consumers {
		if len(c.ID) > 4 && c.ID[:4] == "app:" {
			count++
		}
	}
	if count != 7 {
		t.Fatal("provider paths were not protected", r.Consumers)
	}
}

func TestContainerOverlayProtectsApplicationUseWithoutClaimingHostRoot(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1000000,"serial":"one","fstype":"ext4","uuid":"fs1"}]}`)
	h.files["/proc/self/mountinfo"] = "35 1 8:16 / /mnt/data rw - ext4 /dev/sdb rw\n36 35 0:41 / /mnt/data/docker/overlay2/layer/merged rw - overlay overlay rw,lowerdir=/mnt/data/docker/overlay2/lower,upperdir=/mnt/data/docker/overlay2/layer/diff,workdir=/mnt/data/docker/overlay2/layer/work\n"
	h.outputs["uci"] = "package dockerd\nconfig globals 'globals'\n option data_root '/mnt/data/docker'\n"
	snapshot := New(h).Snapshot(context.Background(), true)
	disk := resource(t, snapshot, "/dev/sdb", "disk")
	if disk.Protected {
		t.Fatal("container storage incorrectly became the host root disk")
	}
	found := false
	for _, c := range disk.Consumers {
		if c.ID == "app:dockerd:/mnt/data/docker" {
			found = true
		}
	}
	if !found {
		t.Fatal("running application protection was lost", disk)
	}
}
