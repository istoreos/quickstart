package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRootPointMonitorRequiresDurableAcceptanceSignal(t *testing.T) {
	for _, tc := range []struct {
		name      string
		signal    []byte
		wantError bool
	}{
		{"preflight refusal closes pipe", nil, true},
		{"unrecognized signal cannot authorize observer", []byte{2}, true},
		{"durable intent callback admits observation", []byte{1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			done := make(chan error, 1)
			go func() { done <- waitRootPointAcceptanceM4(context.Background(), r) }()
			select {
			case err := <-done:
				t.Fatalf("observer admitted before worker callback: %v", err)
			case <-time.After(10 * time.Millisecond):
			}
			if len(tc.signal) != 0 {
				if _, err = w.Write(tc.signal); err != nil {
					t.Fatal(err)
				}
			}
			w.Close()
			select {
			case err := <-done:
				if (err != nil) != tc.wantError {
					t.Fatalf("got %v, wantError %v", err, tc.wantError)
				}
			case <-time.After(time.Second):
				t.Fatal("observer did not finish")
			}
		})
	}
}

func TestRootPointMonitorCancellationUnblocksUnacceptedWorker(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitRootPointAcceptanceM4(ctx, r) == nil {
		t.Fatal("cancelled preflight admitted observer")
	}
}
