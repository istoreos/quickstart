package hostapp

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProtectionAdapterUsesPublicOwnerActionProtocol(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-protection-contract-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "owner.sock")
	listener, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	type received struct {
		body              map[string]any
		cookie, key, csrf string
	}
	messages := make(chan received, 4)
	const environment = "01a20529-bd29-7ff0-a52e-2ee036c1812b"
	const point = "01a2060e-a293-7e90-9c0a-e72458d9ace2"
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		cookie, _ := r.Cookie("linkease_openwrt_sid")
		value := ""
		if cookie != nil {
			value = cookie.Value
		}
		messages <- received{body, value, r.Header.Get("Idempotency-Key"), r.Header.Get("X-LightHost-CSRF")}
		json.NewEncoder(w).Encode(ProtectionOperation{ID: point, State: "queued"})
	})}
	defer server.Close()
	go server.Serve(listener)
	n := Native{OwnerSocket: socket}
	for _, spec := range []struct {
		action, name string
		expected     map[string]any
	}{
		{"restore_snapshot", "", map[string]any{"kind": "restore_snapshot", "environmentId": environment, "expectedGeneration": float64(9)}},
		{"clone_snapshot", "独立主机", map[string]any{"kind": "clone_snapshot", "environmentId": environment, "newEnvironmentName": "独立主机"}},
		{"delete_snapshot", "", map[string]any{"kind": "delete", "environmentId": environment}},
	} {
		if _, e = n.ProtectionAction(context.Background(), "fixture-session-value", "same-operation-key", point, environment, spec.action, spec.name, 9); e != nil {
			t.Fatal(e)
		}
		got := <-messages
		if !reflect.DeepEqual(got.body, spec.expected) || got.cookie != "fixture-session-value" || got.key != "same-operation-key" || got.csrf != "1" {
			t.Fatal("owner protocol drift", got.body)
		}
	}
	if _, e = n.CreateProtectionPoint(context.Background(), "fixture-session-value", "same-operation-key", environment, strings.Repeat("界", 81)); e == nil {
		t.Fatal("name beyond owner limit reached the transport")
	}
}

func TestProtectionRequestsUseOwnerIdentityGenerationAndOriginalProtocol(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-point-owner-*")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "owner.sock")
	listener, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	env, point, operation := "01234567-1234-1234-1234-0123456789ab", "01234567-1234-1234-1234-0123456789ac", "01234567-1234-1234-1234-0123456789ad"
	posts := 0
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, e := r.Cookie("linkease_openwrt_sid")
		if e != nil || cookie.Value != "owner-transient-session-1234" {
			t.Error("session cookie missing")
			w.WriteHeader(401)
			return
		}
		if r.Method == "POST" {
			posts++
			if r.Header.Get("X-LightHost-CSRF") != "1" || r.Header.Get("Idempotency-Key") != "original-point-key" {
				t.Error("owner request headers")
			}
		}
		switch r.URL.Path {
		case "/apps/lighthost/api/v1/environments":
			json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{"id": env, "kind": "system_container", "generation": 8, "actualState": "running"}}})
		case "/apps/lighthost/api/v1/environments/" + env + "/protection-points":
			if r.Method == "GET" {
				json.NewEncoder(w).Encode(map[string]any{"items": []any{map[string]any{"id": point, "environmentId": env, "kind": "snapshot", "state": "available", "consistency": "stopped"}}})
				return
			}
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["kind"] != "snapshot" || in["consistency"] != "stopped" || in["displayName"] != "point label" {
				t.Error(in)
			}
			json.NewEncoder(w).Encode(map[string]any{"operationId": operation, "state": "queued"})
		case "/apps/lighthost/api/v1/protection-points/" + point + "/actions":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["kind"] != "restore_snapshot" || in["environmentId"] != env || in["expectedGeneration"] != float64(8) {
				t.Error(in)
			}
			json.NewEncoder(w).Encode(map[string]any{"operationId": operation, "state": "queued"})
		case "/apps/lighthost/api/v1/operations/" + operation:
			json.NewEncoder(w).Encode(map[string]any{"operationId": operation, "state": "succeeded"})
		default:
			t.Error("unexpected owner route", r.URL.Path)
			w.WriteHeader(404)
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	n := Native{OwnerSocket: socket}
	ctx := context.Background()
	session := "owner-transient-session-1234"
	envs, e := n.ProtectionEnvironments(ctx, session)
	if e != nil || len(envs) != 1 || envs[0].Kind != "system_container" {
		t.Fatal(envs, e)
	}
	points, e := n.ProtectionPoints(ctx, session, env)
	if e != nil || len(points) != 1 || points[0].ID != point {
		t.Fatal(points, e)
	}
	ref, e := n.CreateProtectionPoint(ctx, session, "original-point-key", env, "point label")
	if e != nil || ref.ID != operation {
		t.Fatal(ref, e)
	}
	_, e = n.ProtectionAction(ctx, session, "original-point-key", point, env, "restore_snapshot", "", 8)
	if e != nil {
		t.Fatal(e)
	}
	op, e := n.ReadProtectionOperation(ctx, session, operation)
	if e != nil || op.State != "succeeded" {
		t.Fatal(op, e)
	}
	if _, e = n.ProtectionAction(ctx, session, "original-point-key", point, env, "restore_snapshot", "", 0); e == nil {
		t.Fatal("generation omitted")
	}
	if _, e = n.ProtectionAction(ctx, session, "original-point-key", point, env, "lvremove", "", 8); e == nil {
		t.Fatal("arbitrary action")
	}
	if _, e = n.ProtectionPoints(ctx, session, "../../devices"); e == nil {
		t.Fatal("arbitrary owner path")
	}
	if posts != 2 {
		t.Fatal("invalid input reached owner", posts)
	}
}
