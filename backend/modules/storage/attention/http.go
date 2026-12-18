package attention

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func allowedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsUnspecified() && ip.Zone() == ""
}
func ValidateChannel(c Channel) error {
	if !c.Enabled && c.URL == "" && c.Secret == "" {
		return nil
	}
	u, e := url.Parse(c.URL)
	if e != nil || len(c.URL) > 2048 || u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return errors.New("CHANNEL_URL_INVALID: 使用不含账号、查询参数或片段的HTTP(S)目的地址")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return errors.New("CHANNEL_PORT_INVALID")
		}
	}
	if ip, e := netip.ParseAddr(u.Hostname()); e == nil && !allowedIP(ip) {
		return errors.New("CHANNEL_ADDRESS_FORBIDDEN: 不支持回环、链路本地或特殊地址")
	}
	if strings.EqualFold(u.Hostname(), "localhost") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
		return errors.New("CHANNEL_ADDRESS_FORBIDDEN")
	}
	if len(c.Secret) > 2048 || strings.IndexFunc(c.Secret, unicode.IsControl) >= 0 || c.Secret != "" && u.Scheme != "https" {
		return errors.New("CHANNEL_SECRET_INVALID: 凭据仅通过HTTPS发送")
	}
	return nil
}

type HTTPSender struct{}

func (HTTPSender) Send(ctx context.Context, c Channel, p Payload) error {
	if e := ValidateChannel(c); e != nil {
		return e
	}
	if !c.Enabled {
		return errors.New("CHANNEL_DISABLED")
	}
	raw, e := json.Marshal(p)
	if e != nil || len(raw) > 4096 {
		return errors.New("CHANNEL_PAYLOAD_INVALID")
	}
	transport := &http.Transport{TLSHandshakeTimeout: 4 * time.Second, ResponseHeaderTimeout: 5 * time.Second, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(address)
		if e != nil {
			return nil, e
		}
		ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if e != nil || len(ips) == 0 {
			return nil, errors.New("CHANNEL_DNS_FAILED")
		}
		for _, ip := range ips {
			if !allowedIP(ip) {
				return nil, errors.New("CHANNEL_ADDRESS_FORBIDDEN")
			}
		}
		var last error
		for _, ip := range ips {
			conn, e := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return conn, nil
			}
			last = e
		}
		return nil, last
	}
	request, e := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(raw))
	if e != nil {
		return e
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", p.DeliveryID)
	if c.Secret != "" {
		request.Header.Set("Authorization", "Bearer "+c.Secret)
	}
	client := http.Client{Transport: transport, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Do(request)
	if e != nil {
		return errors.New("CHANNEL_REQUEST_UNCONFIRMED")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1024))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New("CHANNEL_RECEIVER_REJECTED")
	}
	return nil
}
