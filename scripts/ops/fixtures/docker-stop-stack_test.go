package main

import (
	"strings"
	"testing"
)

func TestExactTermTarget(t *testing.T) {
	line := "daemon-12 [0] 15.200: signal_generate: sig=15 errno=0 code=0 comm=dockerd pid=123 grp=1 res=0"
	if !termFor(line, 123) {
		t.Fatal("actual native TERM must be detected")
	}
	for _, wrong := range []string{strings.Replace(line, "pid=123 ", "pid=1234 ", 1), strings.Replace(line, "sig=15 ", "sig=9 ", 1), strings.Replace(line, "res=0", "res=1", 1)} {
		if termFor(wrong, 123) {
			t.Fatal("foreign or failed signal must not authorize sampling")
		}
	}
}
func TestStartTickWithComplexComm(t *testing.T) {
	f := []string{"S", "1"}
	for len(f) < 19 {
		f = append(f, "0")
	}
	f = append(f, "98765")
	value, err := startTick("123 (daemon ) name) " + strings.Join(f, " "))
	if err != nil || value != "98765" {
		t.Fatal(value, err)
	}
	for _, bad := range []string{"123 no-comm", "123 (daemon) S 1", "123 (daemon) " + strings.Join(f[:19], " ") + " invalid"} {
		if _, err := startTick(bad); err == nil {
			t.Fatal("invalid identity accepted")
		}
	}
}
