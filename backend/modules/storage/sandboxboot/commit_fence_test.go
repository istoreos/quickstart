package sandboxboot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitVolumeFenceSurvivesUpperWorkClearAndBlocksUnownedActivation(t *testing.T) {
	r, _ := commitFixture(t)
	r = commitStage(r, "staging")
	dir := restoreStateTestDir(t)
	s := commitFenceStore{Path: filepath.Join(dir, commitFenceName)}
	if e := s.check(nil); e != nil {
		t.Fatal(e)
	}
	if e := s.create(r); e != nil {
		t.Fatal(e)
	}
	if e := s.create(r); e == nil {
		t.Fatal("existing fence adopted for replay")
	}
	if e := s.check(&r); e != nil {
		t.Fatal(e)
	}
	if e := s.check(nil); e == nil {
		t.Fatal("missing intent activated unfinished volume")
	}
	other := copyResetIntent(r)
	other.TaskID = strings.Repeat("f", 64)
	if e := s.check(&other); e == nil {
		t.Fatal("other owner admitted")
	}
	for _, phase := range []string{"requested", "writing", "base-verified", "clearing"} {
		n := commitStage(r, phase)
		progress := rootResetProgress{Objects: 4, RemovedObjects: 3, ManifestSHA256: strings.Repeat("9", 64)}
		if e := s.finish(n, progress); e == nil {
			t.Fatal("partial cleanup removed fence", phase)
		}
	}
	r = commitStage(r, "clearing")
	progress := *r.Commit.Cleanup
	progress.RemovedObjects = progress.Objects
	if e := s.finish(r, progress); e != nil {
		t.Fatal(e)
	}
	if e := s.check(nil); e != nil {
		t.Fatal("fully verified volume still blocked", e)
	}
	if e := s.finish(r, progress); e == nil {
		t.Fatal("missing fence silently adopted")
	}
}

func TestCommitFenceUnknownOrChangedMetadataNeverGrantsActivation(t *testing.T) {
	for _, mode := range []string{"unknown-field", "symlink", "writable", "foreign-fs", "foreign-boot", "wrong-kind"} {
		t.Run(mode, func(t *testing.T) {
			r, _ := commitFixture(t)
			r = commitStage(r, "staging")
			s := commitFenceStore{Path: filepath.Join(restoreStateTestDir(t), commitFenceName)}
			f := expectedCommitFence(r)
			switch mode {
			case "foreign-fs":
				f.Volume.FSUUID = "11111111-1111-4111-8111-111111111111"
			case "foreign-boot":
				f.BootID = "66666666-6666-4666-8666-666666666666"
			case "wrong-kind":
				f.Volume.Protocol = "other"
			}
			raw, _ := json.Marshal(f)
			if mode == "unknown-field" {
				raw = append([]byte(`{"extra":true,`), raw[1:]...)
			}
			if e := os.WriteFile(s.Path, raw, 0600); e != nil {
				t.Fatal(e)
			}
			if mode == "writable" {
				if e := os.Chmod(s.Path, 0666); e != nil {
					t.Fatal(e)
				}
			}
			if mode == "symlink" {
				other := s.Path + ".other"
				if e := os.Rename(s.Path, other); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(other, s.Path); e != nil {
					t.Fatal(e)
				}
			}
			if e := s.check(nil); e == nil {
				t.Fatal("unknown fence activated root")
			}
			if e := s.check(&r); e == nil {
				t.Fatal("changed fence admitted owner")
			}
			if e := s.create(r); e == nil {
				t.Fatal("changed fence overwritten")
			}
		})
	}
}
