package ownership

import (
	"os"
	"path/filepath"
	"testing"
)

func validRegistry() Registry {
	return Registry{Version: 1, Pools: []Pool{{ID: "pool1", Source: Source{Key: "test-image:one", Bytes: "536870912", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv-one", VGUUID: "vg-one", PoolUUID: "lv-pool", State: "ready"}}, Volumes: []Volume{{ID: "vol1", State: "ready", ReservationBytes: "67108864", UUID: "lv-one", PoolID: "pool1", Name: "docker_one", Purpose: "docker", FSUUID: "fs-one"}}}
}
func TestRegistryAtomicPersistenceRejectsExternalEditsAndUnsafeFile(t *testing.T) {
	// Exercise the production ancestor policy as well: some build-cache project
	// directories are deliberately group writable, unlike this private fixture.
	dir, err := os.MkdirTemp("/tmp", "quickstart-ownership-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s := Store{Path: filepath.Join(dir, "system-volumes.json")}
	r, raw, err := s.Load()
	if err != nil || len(r.Pools) != 0 || raw != nil {
		t.Fatal(r, err)
	}
	r = validRegistry()
	if err = s.Save(r, raw); err != nil {
		t.Fatal(err)
	}
	got, original, err := s.Load()
	if err != nil || got.Pools[0].VGUUID != "vg-one" {
		t.Fatal(got, err)
	}
	changed := append(append([]byte{}, original...), '\n')
	if err = os.WriteFile(s.Path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	r.Volumes = []Volume{}
	if err = s.Save(r, original); err == nil {
		t.Fatal("overwrote external edit")
	}
	after, _ := os.ReadFile(s.Path)
	if string(after) != string(changed) {
		t.Fatal("changed rejected file")
	}
	if err = os.Chmod(s.Path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Load(); err == nil {
		t.Fatal("world readable proof accepted")
	}
	if err = os.Remove(s.Path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(t.TempDir(), "other"), s.Path); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Load(); err == nil {
		t.Fatal("symlink proof accepted")
	}
}
func TestRegistryRejectsIncompleteAmbiguousOrForeignOwnership(t *testing.T) {
	for _, change := range []func(*Registry){
		func(r *Registry) { r.Pools[0].PVUUID = "" },
		func(r *Registry) { r.Pools[0].State = "unknown" },
		func(r *Registry) { r.Pools = append(r.Pools, r.Pools[0]) },
		func(r *Registry) { r.Volumes[0].UUID = r.Pools[0].PoolUUID },
		func(r *Registry) { r.Volumes[0].Purpose = "sandbox" },
		func(r *Registry) { r.Volumes[0].PoolID = "foreign" },
		func(r *Registry) { r.Pools[0].VGName = "x;touch /tmp/owned" },
	} {
		r := validRegistry()
		change(&r)
		if r.Validate() == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	for _, raw := range []string{`null`, `{}`, `{"version":1,"pools":[],"volumes":[],"extra":true}`, `{"version":1,"pools":[],"volumes":[]} {}`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}
