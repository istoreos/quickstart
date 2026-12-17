package attention

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func receiverForTest(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	addresses, e := net.InterfaceAddrs()
	if e != nil {
		t.Skip(e)
	}
	for _, address := range addresses {
		ip, _, e := net.ParseCIDR(address.String())
		if e != nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		listener, e := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
		if e != nil {
			continue
		}
		server := httptest.NewUnstartedServer(handler)
		server.Listener = listener
		server.Start()
		t.Cleanup(server.Close)
		return server
	}
	t.Skip("no local unicast interface for native address-policy test")
	return nil
}
func TestNativeSenderDoesNotFollowRedirectAndKeepsDeliveryIdentity(t *testing.T) {
	var calls atomic.Int32
	server := receiverForTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "/unexpected")
			w.WriteHeader(302)
			return
		}
		if r.URL.Path != "/accepted" {
			t.Error("followed redirect")
		}
		if r.Header.Get("Idempotency-Key") != "delivery-stable" || r.Header.Get("Authorization") != "" {
			t.Error("headers", r.Header)
		}
		var p Payload
		if json.NewDecoder(r.Body).Decode(&p) != nil || p.DeliveryID != "delivery-stable" {
			t.Error("payload")
		}
		w.WriteHeader(202)
	})
	sender := HTTPSender{}
	payload := Payload{Version: 1, DeliveryID: "delivery-stable"}
	if sender.Send(context.Background(), Channel{Enabled: true, URL: server.URL + "/redirect"}, payload) == nil {
		t.Fatal("redirect accepted")
	}
	if calls.Load() != 1 {
		t.Fatal("redirect made multiple requests")
	}
	require(t, sender.Send(context.Background(), Channel{Enabled: true, URL: server.URL + "/accepted"}, payload))
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	if sender.Send(context.Background(), Channel{Enabled: true, URL: server.URL + "/accepted", Secret: "private"}, payload) == nil {
		t.Fatal("credential sent over HTTP")
	}
	if calls.Load() != 2 {
		t.Fatal("credential validation happened after request")
	}
}

type busyLocker struct{}

func (busyLocker) WithHostLease(context.Context, func(context.Context) error) error {
	return &net.OpError{Op: "test", Net: "busy"}
}
func TestDiagnosticExportDoesNotNeedStorageWriteLeaseOrCreateMetadata(t *testing.T) {
	s, source, _ := setup(t)
	s.locker = busyLocker{}
	source.o.Snapshot.ReadState = "stale"
	d, e := s.Diagnostics(context.Background(), nil)
	require(t, e)
	if !d.Partial || len(d.Resources) != 1 || strings.Contains(d.Resources[0].Reference, "PRIVATE") {
		t.Fatal(d)
	}
	if _, e := s.store.Load(&document{}); e != nil {
		t.Fatal(e)
	}
}
