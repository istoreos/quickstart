package inventory

import (
	"strings"
	"testing"
)

func TestResetFstabValidationIsStrictWithoutChangingDiscovery(t *testing.T) {
	for _, raw := range []string{"", "# comment only\n", "not-uci private-fixture-value\n", "option target '/mnt/data'\n", "config mount 'bad section'\n", "config\n", "config mount\noption target 'unterminated\n", "package samba4\nconfig mount\n", "config unknown\n", "config global\noption name '\x00'\n", "config global\noption name '\xff'\n", strings.Repeat("config mount\n", 1025)} {
		if err := ValidateFstabSyntax([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-fixture-value") {
			t.Fatal("unknown config accepted or disclosed", err)
		}
	}
	for _, raw := range []string{"config global\n option anon_mount '0'\n", "package fstab\nconfig mount 'data'\n option target '/mnt/my data'\n option password 'private-fixture-value'\n", "config swap\n option enabled '1'\n"} {
		if err := ValidateFstabSyntax([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ParseFstab([]byte("not-uci ignored-by-existing-discovery\n")); err != nil {
		t.Fatal("existing inventory behavior changed", err)
	}
}
