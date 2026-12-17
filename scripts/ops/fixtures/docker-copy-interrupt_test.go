package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessIdentityIncludesParentAndStartAcrossCommandSpaces(t *testing.T) {
	p := filepath.Join(t.TempDir(), "stat")
	f := append([]string{"S", "123"}, strings.Fields(strings.Repeat("0 ", 17))...)
	f = append(f, "987654")
	if err := os.WriteFile(p, []byte("456 (rsync copy (owned)) "+strings.Join(f, " ")), 0600); err != nil {
		t.Fatal(err)
	}
	parent, start, err := process(p)
	if err != nil || parent != 123 || start != "987654" {
		t.Fatalf("identity: %d %q %v", parent, start, err)
	}
}

func TestProcessIdentityCannotPromoteMissingOrMalformedStart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "stat")
	for _, raw := range []string{"456 rsync S", "456 (rsync) S 123", "456 (rsync) S 123 " + strings.Repeat("0 ", 17) + "unknown"} {
		if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := process(p); err == nil {
			t.Fatal("unverified process identity admitted")
		}
	}
}
