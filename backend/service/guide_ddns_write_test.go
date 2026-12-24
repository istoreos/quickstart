package service

import (
	"context"
	"errors"
	simplejson "github.com/bitly/go-simplejson"
	"reflect"
	"strings"
	"sync"
	"testing"
)

var guideDDNSWriterTestMu sync.Mutex

func TestDefaultGuideDDNSWriterDelegatesDdnstoEnableAndAddressWrites(t *testing.T) {
	guideDDNSWriterTestMu.Lock()
	defer guideDDNSWriterTestMu.Unlock()

	originalBatchOutErr := writeGuideDDNSBatchOutErr
	defer func() { writeGuideDDNSBatchOutErr = originalBatchOutErr }()

	calls := make([][]string, 0)
	writeGuideDDNSBatchOutErr = func(ctx context.Context, cmds []string, timeout int) (string, string, error) {
		calls = append(calls, append([]string(nil), cmds...))
		return "", "", nil
	}

	writer := newDefaultGuideDDNSWriter()
	if _, err := writer.EnableDdnsto(ctxbgDDNS(), GuideDdnstoEnableInput{Token: "token-abc"}); err != nil {
		t.Fatalf("unexpected ddnsto enable error: %v", err)
	}
	if _, err := writer.UpdateDdnstoAddress(ctxbgDDNS(), GuideDdnstoAddressInput{Address: "https://demo.example.com"}); err != nil {
		t.Fatalf("unexpected ddnsto address error: %v", err)
	}

	expectedEnable := []string{
		"uci set ddnsto.@ddnsto[0].enabled=1",
		"uci set ddnsto.@ddnsto[0].token=token-abc",
		"uci commit ddnsto",
		"/etc/init.d/ddnsto restart",
	}
	expectedAddress := []string{
		"uci set ddnsto.@ddnsto[0].address=https://demo.example.com",
		"uci commit ddnsto",
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 batchOutErr calls, got %d", len(calls))
	}
	if !reflect.DeepEqual(calls[0], expectedEnable) {
		t.Fatalf("unexpected ddnsto enable commands: %#v", calls[0])
	}
	if !reflect.DeepEqual(calls[1], expectedAddress) {
		t.Fatalf("unexpected ddnsto address commands: %#v", calls[1])
	}
}

func TestDefaultGuideDDNSWriterDelegatesDDNSCommandsAndPropagatesErrors(t *testing.T) {
	guideDDNSWriterTestMu.Lock()
	defer guideDDNSWriterTestMu.Unlock()

	originalBatchOutErr := writeGuideDDNSBatchOutErr
	originalBatchRun := writeGuideDDNSBatchRun
	defer func() {
		writeGuideDDNSBatchOutErr = originalBatchOutErr
		writeGuideDDNSBatchRun = originalBatchRun
	}()

	outErr := errors.New("stderr failed")
	writeGuideDDNSBatchOutErr = func(ctx context.Context, cmds []string, timeout int) (string, string, error) {
		return "", "boom", outErr
	}
	writer := newDefaultGuideDDNSWriter()
	if _, err := writer.EnableDdnsto(ctxbgDDNS(), GuideDdnstoEnableInput{Token: "x"}); !errors.Is(err, outErr) {
		t.Fatalf("expected ddnsto enable error, got %v", err)
	}
	if _, err := writer.UpdateDdnstoAddress(ctxbgDDNS(), GuideDdnstoAddressInput{Address: "a"}); !errors.Is(err, outErr) {
		t.Fatalf("expected ddnsto address error, got %v", err)
	}

	var gotDDNS []string
	runErr := errors.New("run failed")
	writeGuideDDNSBatchRun = func(ctx context.Context, cmds []string, timeout int) error {
		gotDDNS = append([]string(nil), cmds...)
		return runErr
	}
	if err := writer.ApplyDDNSConfig(ctxbgDDNS(), []string{"uci set ddns.foo=bar", "uci commit ddns"}); !errors.Is(err, runErr) {
		t.Fatalf("expected ddns apply error, got %v", err)
	}
	if !reflect.DeepEqual(gotDDNS, []string{"uci set ddns.foo=bar", "uci commit ddns"}) {
		t.Fatalf("unexpected ddns commands: %#v", gotDDNS)
	}
}

func TestDefaultGuideDDNSWriterDelegatesDDNSStart(t *testing.T) {
	guideDDNSWriterTestMu.Lock()
	defer guideDDNSWriterTestMu.Unlock()

	originalBatchRun := writeGuideDDNSBatchRun
	defer func() { writeGuideDDNSBatchRun = originalBatchRun }()

	var got []string
	writeGuideDDNSBatchRun = func(ctx context.Context, cmds []string, timeout int) error {
		got = append([]string(nil), cmds...)
		return nil
	}

	writer := newDefaultGuideDDNSWriter()
	if err := writer.StartDDNSService(ctxbgDDNS(), "myddns_ipv4"); err != nil {
		t.Fatalf("unexpected ddns start error: %v", err)
	}
	expected := []string{"/usr/lib/ddns/dynamic_dns_lucihelper.sh -S myddns_ipv4 -- start"}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("unexpected ddns start commands: %#v", got)
	}
}

func ctxbgDDNS() context.Context {
	return context.Background()
}

func TestDdnstoOnboardingPreservesAccountAndVerificationDoesNotWrite(t *testing.T) {
	previousUbus := readGuideDDNSUbusCall
	defer func() { readGuideDDNSUbusCall = previousUbus }()
	readGuideDDNSUbusCall = func(context.Context, string) (*simplejson.Json, error) { return nil, errors.New("read failed") }
	previousRead, previousWrite := readGuideDDNSUciGet, writeGuideDDNSBatchOutErr
	defer func() { readGuideDDNSUciGet, writeGuideDDNSBatchOutErr = previousRead, previousWrite }()
	readGuideDDNSUciGet = func(context.Context, string) (string, error) { return "original-account", nil }
	writes := 0
	writeGuideDDNSBatchOutErr = func(context.Context, []string, int) (string, string, error) { writes++; return "", "", nil }
	writer := newDefaultGuideDDNSWriter()
	if _, err := writer.EnableDdnsto(context.Background(), GuideDdnstoEnableInput{Token: "other-account", PreserveAccount: true}); err == nil || writes != 0 {
		t.Fatal("must reject an account change without writing")
	}
	if _, err := writer.EnableDdnsto(context.Background(), GuideDdnstoEnableInput{Token: "original-account", VerifyOnly: true}); err != nil || writes != 0 {
		t.Fatal("verification must not restart or write")
	}
	if _, err := writer.EnableDdnsto(context.Background(), GuideDdnstoEnableInput{Token: "original-account", PreserveAccount: true}); err != nil || writes != 1 {
		t.Fatal("same-account authorization must still start the service")
	}
	readGuideDDNSUciGet = func(context.Context, string) (string, error) { return "", errors.New("read failed") }
	if _, err := writer.EnableDdnsto(context.Background(), GuideDdnstoEnableInput{Token: "original-account", PreserveAccount: true}); err == nil || writes != 1 {
		t.Fatal("read failures must not replace account credentials")
	}
}

func TestDdnstoFirstBindingRequiresConfirmedMissingToken(t *testing.T) {
	oldRead, oldUbus, oldWrite := readGuideDDNSUciGet, readGuideDDNSUbusCall, writeGuideDDNSBatchOutErr
	defer func() {
		readGuideDDNSUciGet, readGuideDDNSUbusCall, writeGuideDDNSBatchOutErr = oldRead, oldUbus, oldWrite
	}()
	readGuideDDNSUciGet = func(context.Context, string) (string, error) { return "", errors.New("option missing or unreadable") }
	writes := 0
	writeGuideDDNSBatchOutErr = func(context.Context, []string, int) (string, string, error) { writes++; return "", "", nil }
	for _, fixture := range []struct {
		name, data      string
		verify, allowed bool
	}{
		{"first bind", `{"values":{".type":"ddnsto","enabled":"0"}}`, false, true},
		{"verify unbound", `{"values":{".type":"ddnsto"}}`, true, false},
		{"present token read failure", `{"values":{".type":"ddnsto","token":"existing"}}`, false, false},
		{"missing section", `{"values":{}}`, false, false},
		{"invalid response", `{}`, false, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			readGuideDDNSUbusCall = func(_ context.Context, arg string) (*simplejson.Json, error) {
				if arg != `uci get {"config":"ddnsto","section":"@ddnsto[0]"}` {
					t.Fatal("unexpected read")
				}
				return simplejson.NewJson([]byte(fixture.data))
			}
			before := writes
			_, err := newDefaultGuideDDNSWriter().EnableDdnsto(context.Background(), GuideDdnstoEnableInput{Token: "new-account", PreserveAccount: true, VerifyOnly: fixture.verify})
			if (err == nil) != fixture.allowed || (writes > before) != fixture.allowed {
				t.Fatalf("allowed=%v writes=%d error=%v", fixture.allowed, writes-before, err)
			}
		})
	}
}

func TestConcurrentFirstBindingsKeepOneAccount(t *testing.T) {
	oldRead, oldWrite := readGuideDDNSUciGet, writeGuideDDNSBatchOutErr
	defer func() { readGuideDDNSUciGet, writeGuideDDNSBatchOutErr = oldRead, oldWrite }()
	var token string
	readGuideDDNSUciGet = func(context.Context, string) (string, error) { return token, nil }
	writes := 0
	writeGuideDDNSBatchOutErr = func(_ context.Context, cmds []string, _ int) (string, string, error) {
		token = strings.TrimPrefix(cmds[1], "uci set ddnsto.@ddnsto[0].token=")
		writes++
		return "", "", nil
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, account := range []string{"first", "second"} {
		go func() {
			<-start
			_, err := newDefaultGuideDDNSWriter().EnableDdnsto(context.Background(), GuideDdnstoEnableInput{Token: account, PreserveAccount: true})
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if (first == nil) == (second == nil) || writes != 1 {
		t.Fatalf("expected one successful binding, got %v, %v (%d writes)", first, second, writes)
	}
}
