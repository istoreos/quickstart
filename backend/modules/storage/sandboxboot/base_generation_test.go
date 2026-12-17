package sandboxboot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV5BasisNeedsProvisionedGenerationAndNeverRepairsMissingRecord(t *testing.T) {
	r, fw := commitFixture(t)
	store := baseGenerationStore{Path: filepath.Join(restoreStateTestDir(t), "base-generation.json")}
	tree := baseTreeSample{digest: strings.Repeat("a", 64), objects: 3, bytes: 12}
	if _, e := baseWithGeneration(fw, r.Root, tree, store); e == nil {
		t.Fatal("missing mandatory generation accepted")
	}
	if e := checkBaseProvision(fw, r.Root.BaseUUID, store); e == nil {
		t.Fatal("enable capability accepted missing provision")
	}
	if _, e := os.Stat(store.Path); !os.IsNotExist(e) {
		t.Fatal("read manufactured a record")
	}
	raw, e := store.seed(fw.ID(), r.Root.BaseUUID)
	if e != nil {
		t.Fatal(e)
	}
	if e = checkBaseProvision(fw, r.Root.BaseUUID, store); e != nil {
		t.Fatal(e)
	}
	if e = checkBaseProvision(fw, "", store); e == nil {
		t.Fatal("unknown base admitted")
	}
	legacy := fw
	legacy.Version = 4
	if e = checkBaseProvision(legacy, "", baseGenerationStore{Path: store.Path + ".absent"}); e != nil {
		t.Fatal("legacy baseline changed", e)
	}
	before, e := baseWithGeneration(fw, r.Root, tree, store)
	if e != nil || before.Digest == tree.digest {
		t.Fatal("initial basis not distinguished", e)
	}
	if _, e = store.seed(fw.ID(), r.Root.BaseUUID); e == nil {
		t.Fatal("existing generation overwritten")
	}
	if e = os.Remove(store.Path); e != nil {
		t.Fatal(e)
	}
	if _, e = baseWithGeneration(fw, r.Root, tree, store); e == nil {
		t.Fatal("deletion silently became a new baseline")
	}
	if len(raw) == 0 {
		t.Fatal("missing fixture")
	}
}
func TestGenerationPublicationNeedsActualReadbackAndKeepsOldPointsIncompatibleEvenForNoop(t *testing.T) {
	r, fw := commitFixture(t)
	store := baseGenerationStore{Path: filepath.Join(restoreStateTestDir(t), "base-generation.json")}
	raw, e := store.seed(fw.ID(), r.Root.BaseUUID)
	if e != nil {
		t.Fatal(e)
	}
	tree := baseTreeSample{digest: strings.Repeat("a", 64), objects: 3, bytes: 12}
	before, e := baseWithGeneration(fw, r.Root, tree, store)
	if e != nil {
		t.Fatal(e)
	}
	r.Commit.Binding.Base = before
	r = commitStage(r, "base-verified")
	result := before
	result.Digest = generationDigest(tree.digest, r.TaskID)
	r.Commit.Progress.ResultBase = &result
	r.Commit.Progress.ResultBase.Objects = 3
	r.Commit.Progress.ResultBase.Bytes = 12
	proof := commitInstallProof{Plan: commitTreePlan{BaseSHA256: strings.Repeat("b", 64), SourceSHA256: r.Commit.Progress.SourceSHA256, TargetSHA256: r.Commit.Progress.TargetSHA256, Objects: 3, Bytes: 12}, BaseTree: tree}
	for _, mode := range []string{"staging", "writing", "unverified", "wrong-source", "wrong-base", "missing-result", "stale", "wrong-bytes", "legacy-owner"} {
		n := copyResetIntent(r)
		p := proof
		previous := raw
		profile := fw
		switch mode {
		case "staging":
			n = commitStage(r, "staging")
		case "writing":
			n = commitStage(r, "writing")
		case "unverified":
			n.Commit.Progress.VerifiedObjects = 2
		case "wrong-source":
			p.Plan.SourceSHA256 = strings.Repeat("e", 64)
		case "wrong-base":
			p.BaseTree.digest = strings.Repeat("f", 64)
		case "missing-result":
			n.Commit.Progress.ResultBase = nil
		case "wrong-bytes":
			p.Plan.Bytes++
		case "legacy-owner":
			profile.Version = 4
		case "stale":
			previous = nil
		}
		if _, e := store.publish(profile, n, p, previous); e == nil {
			t.Fatal("unverified epoch published", mode)
		}
	}
	next, e := store.publish(fw, r, proof, raw)
	if e != nil {
		t.Fatal(e)
	}
	after, e := baseWithGeneration(fw, r.Root, tree, store)
	if e != nil {
		t.Fatal(e)
	}
	if before.Compatible(after) || after.Digest != result.Digest {
		t.Fatal("unchanged bytes revived old point")
	}
	if _, e = store.publish(fw, r, proof, raw); e == nil {
		t.Fatal("stale CAS accepted")
	}
	if _, e = store.publish(fw, r, proof, next); e != nil {
		t.Fatal("same durable record not idempotent", e)
	}
	// A later association on the same base inherits its generation; the original
	// root/point records are never rebound or rewritten to claim compatibility.
	other := r.Root
	other.TaskID = strings.Repeat("1", 64)
	same, e := baseWithGeneration(fw, other, tree, store)
	if e != nil || same != after {
		t.Fatal("maintenance/root replacement lost basis", e)
	}
}
func TestLegacyBaseIdentityUnaffectedAndGenerationScopeFailsClosed(t *testing.T) {
	r, fw := commitFixture(t)
	tree := baseTreeSample{digest: strings.Repeat("a", 64), objects: 1, bytes: 0}
	store := baseGenerationStore{Path: filepath.Join(restoreStateTestDir(t), "base-generation.json")}
	fw.Version = 4
	r.Root.FirmwareID = fw.ID()
	legacy, e := baseWithGeneration(fw, r.Root, tree, store)
	if e != nil || legacy.Digest != tree.digest {
		t.Fatal("legacy digest changed", e)
	}
	fw.Version = 5
	r.Root.FirmwareID = fw.ID()
	raw, e := store.seed(fw.ID(), r.Root.BaseUUID)
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"foreign-base", "foreign-firmware", "unknown-json", "writable", "symlink"} {
		root := r.Root
		switch mode {
		case "foreign-base":
			root.BaseUUID = "11111111-1111-4111-8111-111111111111"
		case "foreign-firmware":
			root.FirmwareID = strings.Repeat("f", 64)
		case "unknown-json":
			bad := append([]byte(`{"extra":true,`), raw[1:]...)
			os.WriteFile(store.Path, bad, 0600)
		case "writable":
			os.Chmod(store.Path, 0644)
		case "symlink":
			os.Remove(store.Path)
			os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), store.Path)
		}
		if _, e := baseWithGeneration(fw, root, tree, store); e == nil {
			t.Fatal("unverified generation accepted", mode)
		}
		os.Remove(store.Path)
		if e = os.WriteFile(store.Path, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
