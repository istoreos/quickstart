package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/istoreos/quickstart/backend/models"
	"net/http"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/internal/httpapi"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"github.com/julienschmidt/httprouter"
)

const RaidConfirmationHeader = "X-Storage-Confirmation"

// The ticket is a short reference to a bounded, expiring, read-only preflight.
// The original RAID POST body/protocol is unchanged. Restart requires a new
// preview; accepted idempotent tasks remain durable in the execution manager.
type RaidConfirmations struct {
	mu      sync.Mutex
	tasks   *execution.Manager
	entries map[string]execution.Plan
	limit   int
}
type RaidApproval struct {
	Ticket    string           `json:"ticket"`
	Effect    string           `json:"effect"`
	ExpiresAt time.Time        `json:"expiresAt"`
	Check     writeguard.Check `json:"check"`
}

func NewRaidConfirmations(tasks *execution.Manager) *RaidConfirmations {
	return &RaidConfirmations{tasks: tasks, entries: map[string]execution.Plan{}, limit: 64}
}
func raidWriteAction(action string) bool {
	switch action {
	case "raid/create", "raid/add", "raid/remove", "raid/recover", "raid/delete", "raid/autofix":
		return true
	}
	return false
}
func (c *RaidConfirmations) purge() {
	for key, plan := range c.entries {
		if !time.Now().Before(plan.ExpiresAt) {
			delete(c.entries, key)
		}
	}
}
func (c *RaidConfirmations) Prepare(ctx context.Context, action string, body []byte, allowed bool) (RaidApproval, error) {
	if !raidWriteAction(action) {
		return RaidApproval{}, errors.New("RAID_ACTION_INVALID")
	}
	if len(body) == 0 || !json.Valid(body) || bytes.TrimSpace(body)[0] != '{' {
		return RaidApproval{}, errors.New("RAID_BODY_INVALID")
	}
	plan, err := c.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		return legacyRequest(action, body, snapshot)
	})
	if err != nil {
		return RaidApproval{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.purge()
	if len(c.entries) >= c.limit {
		return RaidApproval{}, errors.New("CONFIRMATION_LIMIT: 待确认操作较多，请稍后重新核对")
	}
	c.entries[plan.Signature] = plan
	effect := action
	if action == "raid/recover" {
		var params map[string]string
		_ = json.Unmarshal(plan.Request.Parameters, &params)
		if params["existingRaidMember"] != "" {
			effect = "raid/recover-existing"
		}
	}
	return RaidApproval{Ticket: plan.Signature, Effect: effect, ExpiresAt: plan.ExpiresAt, Check: plan.Check}, nil
}
func (c *RaidConfirmations) lookup(ticket, action string, body []byte) (execution.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.purge()
	plan, ok := c.entries[ticket]
	if !ok {
		return execution.Plan{}, errors.New("CONFIRMATION_EXPIRED: 请重新核对操作")
	}
	digest := sha256.Sum256(body)
	var params map[string]string
	if json.Unmarshal(plan.Request.Parameters, &params) != nil || plan.Request.Action != action || params["requestDigest"] != hex.EncodeToString(digest[:]) {
		return execution.Plan{}, errors.New("CONFIRMATION_CHANGED: 操作内容已改变，请重新核对")
	}
	return plan, nil
}
func RegisterRaidConfirmationRoutes(router *httprouter.Router, confirmations *RaidConfirmations) {
	httpapi.PostJSON(router, "/cgi-bin/luci/istore/storage/v1/raid/prepare/", func(ctx context.Context, r *http.Request) (any, error) {
		input, err := decodeStorage[models.StorageRAIDPrepareRequest](r)
		if err != nil {
			return nil, err
		}
		approval, err := confirmations.Prepare(ctx, input.Action, storageRaw(input.Body), inventory.ForRequest(ctx, inventory.Snapshot{}).Has("authorization"))
		return storageResponse(approval), err
	})
}
