package hostapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var ownerResourceID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ProtectionPoint is the owner's identity and scope, never an inferred host LV.
type ProtectionPoint struct {
	ID                string     `json:"id"`
	EnvironmentID     string     `json:"environmentId"`
	Kind              string     `json:"kind"`
	DisplayName       string     `json:"displayName"`
	State             string     `json:"state"`
	Consistency       string     `json:"consistency"`
	Scope             string     `json:"scope,omitempty"`
	ManagedDiskCount  *int       `json:"managedDiskCount,omitempty"`
	SizeBytes         *int64     `json:"sizeBytes,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	VerifiedAt        *time.Time `json:"verifiedAt,omitempty"`
	UnavailableReason string     `json:"unavailableReason,omitempty"`
}
type ProtectionEnvironment struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"`
	Generation  int    `json:"generation"`
	ActualState string `json:"actualState"`
}
type ProtectionOperation struct {
	ID    string          `json:"operationId"`
	State string          `json:"state"`
	Error json.RawMessage `json:"error,omitempty"`
}

func (n Native) ProtectionEnvironments(ctx context.Context, session string) ([]ProtectionEnvironment, error) {
	var out struct {
		Items []ProtectionEnvironment `json:"items"`
	}
	e := n.owner(ctx, session, http.MethodGet, "/environments", "", nil, &out)
	if e != nil {
		return nil, e
	}
	if out.Items == nil {
		return nil, errors.New("LIGHTHOST_ENVIRONMENT_RESPONSE_INVALID")
	}
	for _, v := range out.Items {
		if !ownerResourceID.MatchString(v.ID) || v.Generation < 1 || (v.Kind != "system_container" && v.Kind != "virtual_machine") {
			return nil, errors.New("LIGHTHOST_ENVIRONMENT_RESPONSE_INVALID")
		}
	}
	return out.Items, nil
}
func (n Native) ProtectionPoints(ctx context.Context, session, environment string) ([]ProtectionPoint, error) {
	if !ownerResourceID.MatchString(environment) {
		return nil, errors.New("LIGHTHOST_ENVIRONMENT_ID_INVALID")
	}
	var out struct {
		Items []ProtectionPoint `json:"items"`
	}
	e := n.owner(ctx, session, http.MethodGet, "/environments/"+environment+"/protection-points", "", nil, &out)
	if e != nil {
		return nil, e
	}
	if out.Items == nil {
		return nil, errors.New("LIGHTHOST_POINT_RESPONSE_INVALID")
	}
	for _, v := range out.Items {
		if !ownerResourceID.MatchString(v.ID) || v.EnvironmentID != environment || (v.Kind != "snapshot" && v.Kind != "backup") {
			return nil, errors.New("LIGHTHOST_POINT_RESPONSE_INVALID")
		}
	}
	return out.Items, nil
}
func (n Native) CreateProtectionPoint(ctx context.Context, session, key, environment, name string) (ProtectionOperation, error) {
	if !ownerResourceID.MatchString(environment) || !validProtectionName(name) {
		return ProtectionOperation{}, errors.New("LIGHTHOST_POINT_REQUEST_INVALID")
	}
	return n.protectionSubmit(ctx, session, key, "/environments/"+environment+"/protection-points", map[string]any{"kind": "snapshot", "consistency": "stopped", "displayName": name})
}
func (n Native) ProtectionAction(ctx context.Context, session, key, point, environment, action, name string, generation int) (ProtectionOperation, error) {
	if !ownerResourceID.MatchString(point) || !ownerResourceID.MatchString(environment) {
		return ProtectionOperation{}, errors.New("LIGHTHOST_POINT_REQUEST_INVALID")
	}
	switch action {
	case "delete_snapshot":
	case "restore_snapshot":
		if generation < 1 {
			return ProtectionOperation{}, errors.New("LIGHTHOST_GENERATION_REQUIRED")
		}
	case "clone_snapshot":
		if !validProtectionName(name) {
			return ProtectionOperation{}, errors.New("LIGHTHOST_CLONE_NAME_INVALID")
		}
	default:
		return ProtectionOperation{}, errors.New("LIGHTHOST_POINT_ACTION_UNSUPPORTED")
	}
	payload := map[string]any{"kind": action, "environmentId": environment}
	switch action {
	case "delete_snapshot":
		payload["kind"] = "delete"
	case "restore_snapshot":
		payload["expectedGeneration"] = generation
	case "clone_snapshot":
		payload["newEnvironmentName"] = name
	}
	return n.protectionSubmit(ctx, session, key, "/protection-points/"+point+"/actions", payload)
}
func validProtectionName(name string) bool {
	return utf8.ValidString(name) && strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= 80 && !strings.ContainsAny(name, "\x00\r\n")
}
func (n Native) protectionSubmit(ctx context.Context, session, key, path string, payload any) (ProtectionOperation, error) {
	if len(key) < 8 || len(key) > 128 {
		return ProtectionOperation{}, errors.New("LIGHTHOST_IDEMPOTENCY_REQUIRED")
	}
	var ref ProtectionOperation
	e := n.owner(ctx, session, http.MethodPost, path, key, payload, &ref)
	if e == nil && !ownerResourceID.MatchString(ref.ID) {
		e = errors.New("LIGHTHOST_POINT_OPERATION_INVALID")
	}
	return ref, e
}
func (n Native) ReadProtectionOperation(ctx context.Context, session, id string) (ProtectionOperation, error) {
	if !ownerResourceID.MatchString(id) {
		return ProtectionOperation{}, errors.New("LIGHTHOST_POINT_OPERATION_INVALID")
	}
	var out ProtectionOperation
	e := n.owner(ctx, session, http.MethodGet, "/operations/"+id, "", nil, &out)
	if e == nil && out.ID != id {
		e = errors.New("LIGHTHOST_POINT_OPERATION_MISMATCH")
	}
	return out, e
}
