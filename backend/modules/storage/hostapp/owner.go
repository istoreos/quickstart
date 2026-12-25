package hostapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"time"
)

const ownerBase = "http://lighthost/apps/lighthost/api/v1"

var sessionToken = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// Credentials live only in this task closure. They are never persisted in plans,
// registrations, diagnostics or task command argv.
func (n Native) owner(ctx context.Context, session, method, path, key string, payload any, target any) error {
	if !sessionToken.MatchString(session) {
		return errors.New("LIGHTHOST_SESSION_REQUIRED: 请重新登录后核对原任务；不会重做初始化")
	}
	socket := n.OwnerSocket
	if socket == "" {
		socket = "/var/run/lighthost/http.sock"
	}
	info, e := os.Lstat(socket)
	if e != nil || info.Mode()&os.ModeSocket == 0 {
		return errors.New("LIGHTHOST_OWNER_STOPPED")
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var body io.Reader
	if payload != nil {
		raw, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		body = bytes.NewReader(raw)
	}
	r, e := http.NewRequestWithContext(ctx, method, ownerBase+path, body)
	if e != nil {
		return e
	}
	r.AddCookie(&http.Cookie{Name: "linkease_openwrt_sid", Value: session})
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-LightHost-CSRF", "1")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	response, e := client.Do(r)
	if e != nil {
		return errors.New("LIGHTHOST_OWNER_UNREACHABLE")
	}
	defer response.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	if e != nil || len(raw) > 1024*1024 {
		return errors.New("LIGHTHOST_OWNER_RESPONSE_LIMIT")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if response.StatusCode == 401 {
			return errors.New("LIGHTHOST_SESSION_EXPIRED: 请重新登录并核对原交接记录")
		}
		return errors.New("LIGHTHOST_OWNER_REJECTED: 接收方拒绝请求，请在所有者页面查看检查项")
	}
	if target != nil {
		if e = json.Unmarshal(raw, target); e != nil {
			return errors.New("LIGHTHOST_OWNER_RESPONSE_INVALID")
		}
	}
	return nil
}

type setupView struct {
	State    string `json:"state"`
	DataRoot struct {
		Path           string `json:"path"`
		Filesystem     string `json:"filesystem"`
		AvailableBytes int64  `json:"availableBytes"`
	} `json:"dataRoot"`
	Checks []struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Blocking bool   `json:"blocking"`
	} `json:"checks"`
}

func (n Native) setup(ctx context.Context, s State, session string) (setupView, error) {
	var view setupView
	e := n.owner(ctx, session, http.MethodGet, "/setup", "", nil, &view)
	if e != nil {
		return view, e
	}
	if view.DataRoot.Path != s.Management.Path || view.DataRoot.Filesystem != "ext4" || view.DataRoot.AvailableBytes < int64(MinimumAvailableBytes) || view.Checks == nil {
		return view, errors.New("LIGHTHOST_OWNER_TARGET_MISMATCH")
	}
	for _, c := range view.Checks {
		if c.Blocking && c.Status != "pass" {
			return view, errors.New("LIGHTHOST_OWNER_CHECK_FAILED: " + c.ID)
		}
	}
	return view, nil
}
func (n Native) OwnerReady(ctx context.Context, s State, session string) (bool, error) {
	view, e := n.setup(ctx, s, session)
	if e != nil {
		return false, e
	}
	if view.State != "ready" {
		return false, errors.New("LIGHTHOST_OWNER_NOT_INITIALIZED")
	}
	if e = n.ownerStorage(ctx, s, session); e != nil {
		return false, e
	}
	if _, e = n.Check(ctx, s.Management); e != nil {
		return false, e
	}
	return true, nil
}
func (n Native) Verify(ctx context.Context, s State, session string, checkpoint func(string, string) error) (string, error) {
	deadline := time.Now().Add(30 * time.Second)
	var view setupView
	var err error
	for {
		view, err = n.setup(ctx, s, session)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return s.OperationID, err
		}
		select {
		case <-ctx.Done():
			return s.OperationID, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	if s.OperationID == "" && view.State == "ready" {
		if e := n.ownerStorage(ctx, s, session); e != nil {
			return "", e
		}
		_, e := n.Check(ctx, s.Management)
		return "", e
	}
	id := s.OperationID
	if id == "" {
		if view.State != "review" || s.OwnerKey == "" {
			return "", errors.New("LIGHTHOST_OWNER_SETUP_BLOCKED")
		}
		var ref struct {
			OperationID string `json:"operationId"`
		}
		payload := map[string]any{"kind": "verify", "dataRoot": s.Management.Path, "confirmNoFormat": true}
		if err = n.owner(ctx, session, http.MethodPost, "/setup/actions", "quickstart-"+s.OwnerKey, payload, &ref); err != nil {
			return "", err
		}
		id = ref.OperationID
		if !regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`).MatchString(id) {
			return "", errors.New("LIGHTHOST_OWNER_OPERATION_INVALID")
		}
		if err = checkpoint(id, "accepted"); err != nil {
			return id, err
		}
	}
	for time.Now().Before(deadline) {
		var op struct {
			ID    string `json:"operationId"`
			State string `json:"state"`
		}
		if err = n.owner(ctx, session, http.MethodGet, "/operations/"+id, "", nil, &op); err != nil {
			return id, err
		}
		if op.ID != id {
			return id, errors.New("LIGHTHOST_OWNER_OPERATION_MISMATCH")
		}
		if err = checkpoint(id, op.State); err != nil {
			return id, err
		}
		switch op.State {
		case "failed", "cancelled":
			return id, errors.New("LIGHTHOST_OWNER_VERIFICATION_FAILED: 所有者操作失败；修复检查项后重新核对并显式继续")
		case "succeeded":
			ready, e := n.OwnerReady(ctx, s, session)
			if e != nil {
				return id, e
			}
			if !ready {
				return id, errors.New("LIGHTHOST_OWNER_NOT_READY")
			}
			return id, nil
		case "queued", "running", "pending", "accepted":
		default:
			return id, errors.New("LIGHTHOST_OWNER_OPERATION_STATE_UNKNOWN")
		}
		select {
		case <-ctx.Done():
			return id, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return id, errors.New("LIGHTHOST_OWNER_VERIFICATION_PENDING: 原操作仍待完成，继续将查询同一操作")
}

func (n Native) ownerStorage(ctx context.Context, s State, session string) error {
	if s.Pool == nil {
		return nil
	}
	var host struct {
		RuntimeStorage *struct {
			Pool      string `json:"pool"`
			Driver    string `json:"driver"`
			Total     int64  `json:"totalBytes"`
			Used      int64  `json:"usedBytes"`
			Available int64  `json:"availableBytes"`
		} `json:"runtimeStorage"`
	}
	if e := n.owner(ctx, session, http.MethodGet, "/host", "", nil, &host); e != nil {
		return e
	}
	p := host.RuntimeStorage
	if p == nil || p.Pool != s.Pool.Name || p.Driver != "lvm" || p.Total <= 0 || p.Used < 0 || p.Used > p.Total || p.Available != p.Total-p.Used {
		return errors.New("LIGHTHOST_OWNER_POOL_NOT_READY: 所有者实际运行池与已确认专属VG尚未一致")
	}
	return nil
}
