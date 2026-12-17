package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/homeconfig"
)

// LuCI sends headers first, uploads the body, then reads the response. A
// Connection: close handler must not close before that upload is consumed.
func TestHTTPBodylessRefusalWaitsForProxyUpload(t *testing.T) {
	written := make(chan struct{})
	allow := func(*http.Request) (homeconfig.Access, error) { return homeconfig.Access{Read: true, Write: true}, nil }
	server := httptest.NewServer(secureHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.RespondError(errors.New("CHANNEL_DISABLED"), w)
		close(written)
	}), allow))
	defer server.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, err = fmt.Fprint(conn, "POST /cgi-bin/luci/istore/storage/v1/attention/test/ HTTP/1.1\r\nHost: router.test\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	<-written
	type outcome struct {
		response *http.Response
		err      error
	}
	received := make(chan outcome, 1)
	go func() {
		response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: "POST"})
		received <- outcome{response, err}
	}()
	select {
	case early := <-received:
		if early.response != nil {
			early.response.Body.Close()
		}
		t.Fatal("bodyless handler replied/closed before LuCI upload; unread bytes can reset the proxy", early.err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := io.WriteString(conn, "{}"); err != nil {
		t.Fatal(err)
	}
	result := <-received
	if result.err != nil {
		t.Fatal(result.err)
	}
	defer result.response.Body.Close()
	body, err := io.ReadAll(result.response.Body)
	if err != nil || result.response.StatusCode != 200 || !strings.Contains(string(body), "CHANNEL_DISABLED") || !strings.Contains(result.response.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("denial lost after complete upload: %d %s %v", result.response.StatusCode, body, err)
	}
}
