package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
)

func TestRaidProviderRechecksOriginalApprovalAfterTaskAdmission(t *testing.T) {
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	confirmations := NewRaidConfirmations(manager)
	approval, err := confirmations.Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true)
	if err != nil {
		t.Fatal(err)
	}
	providerResult := make(chan error, 1)
	provider := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A replacement arrives after Submit's admission but before the real
		// provider opens its first source. It must not acquire a new approval.
		reader.s.Resources[0].Identity.Key = "serial:post-admission-replacement"
		session, err := raidexec.Open(r.Context())
		if session != nil {
			session.Close()
		}
		providerResult <- err
		if err != nil {
			json.NewEncoder(w).Encode(map[string]any{"success": -1000, "error": err.Error()})
		} else {
			w.Write([]byte(`{"success":0}`))
		}
	})
	handler := legacyTestWritesWithConfirmations(provider, reader, manager, confirmations)
	callConfirmed(handler, "raid/create", confirmCreateBody, "provider-original-approval", approval.Ticket, true)
	if err := <-providerResult; err == nil || !strings.Contains(err.Error(), "RAID_PLAN_CHANGED") {
		t.Fatal("provider retargeted the admitted operation", err)
	}
	tasks, err := manager.List()
	if err != nil || len(tasks) != 1 || tasks[0].State != "failed" {
		t.Fatal(tasks, err)
	}
}

const confirmCreateBody = `{"level":"raid1","devicePaths":["/dev/sdb","/dev/sdc"]}`

func callConfirmed(handler http.Handler, action, body, key, ticket string, allowed bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/cgi-bin/luci/istore/"+action+"/", strings.NewReader(body))
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set(RaidConfirmationHeader, ticket)
	r = r.WithContext(inventory.WithWriteAccess(r.Context(), allowed))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestRaidConfirmationBindsPreviewToOriginalIdentityAndBody(t *testing.T) {
	for _, change := range []string{"identity", "revision", "body", "action", "permission"} {
		t.Run(change, func(t *testing.T) {
			reader := legacyFixture()
			manager := execution.New(reader, t.TempDir())
			confirmations := NewRaidConfirmations(manager)
			approval, err := confirmations.Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true)
			if err != nil {
				t.Fatal(err)
			}
			if tasks, err := manager.List(); err != nil || len(tasks) != 0 {
				t.Fatal("preview wrote a task", tasks, err)
			}
			body, action, allowed := confirmCreateBody, "raid/create", true
			switch change {
			case "identity":
				reader.s.Resources[0].Identity.Key = "serial:replacement"
			case "revision":
				reader.s.Resources[0].Revision = "different-layout"
			case "body":
				body = strings.Replace(body, "raid1", "raid5", 1)
			case "action":
				action = "raid/delete"
			case "permission":
				allowed = false
			}
			called := false
			handler := legacyTestWritesWithConfirmations(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }), reader, manager, confirmations)
			result := callConfirmed(handler, action, body, "changed-preview-123", approval.Ticket, allowed)
			if called || !bytes.Contains(result.Body.Bytes(), []byte(`"success":-1000`)) {
				t.Fatal(called, result.Body.String())
			}
		})
	}
}

func TestRaidConfirmationSuccessAndDurableReplayWithoutLiveTicket(t *testing.T) {
	reader := legacyFixture()
	dir := t.TempDir()
	manager := execution.New(reader, dir)
	confirmations := NewRaidConfirmations(manager)
	approval, err := confirmations.Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	original := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		binding, ok := approved.From(r.Context())
		if !ok || binding.Reader != reader || binding.Check.Fingerprint != approval.Check.Fingerprint || binding.Request.Action != "raid/create" || binding.Check.Resources[0].Identity.Key != "serial:/dev/sdb" {
			t.Error("provider lost original signed approval", binding, ok)
		}
		calls++
		w.Write([]byte(`{"success":0,"result":{"path":"/dev/md7"}}`))
	})
	handler := legacyTestWritesWithConfirmations(original, reader, manager, confirmations)
	first := callConfirmed(handler, "raid/create", confirmCreateBody, "confirmed-replay-123", approval.Ticket, true)
	if first.Header().Get("X-Storage-Task-ID") == "" || !strings.Contains(first.Body.String(), `"/dev/md7"`) {
		t.Fatal(first.Body.String())
	}
	reader.s.Resources = nil
	// Restart loses previews but cannot cause an accepted write to be repeated.
	restarted := execution.New(reader, dir)
	handler = legacyTestWritesWithConfirmations(original, reader, restarted, NewRaidConfirmations(restarted))
	repeat := callConfirmed(handler, "raid/create", confirmCreateBody, "confirmed-replay-123", approval.Ticket, true)
	if repeat.Body.String() != first.Body.String() || calls != 1 {
		t.Fatal(repeat.Body.String(), calls)
	}
}

func TestRaidConfirmationBoundedExpiresAndRefusesReadOnlyOrInvalidRequests(t *testing.T) {
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	c := NewRaidConfirmations(manager)
	c.limit = 1
	for _, sample := range []struct {
		action, body string
		allowed      bool
	}{
		{"raid/detail", `{}`, true}, {"raid/create", `[]`, true}, {"raid/create", confirmCreateBody, false},
	} {
		if _, err := c.Prepare(context.Background(), sample.action, []byte(sample.body), sample.allowed); err == nil {
			t.Fatal(sample)
		}
	}
	a, err := c.Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true); err == nil {
		t.Fatal("unbounded confirmation cache")
	}
	plan := c.entries[a.Ticket]
	plan.ExpiresAt = time.Now().Add(-time.Second)
	c.entries[a.Ticket] = plan
	if _, err = c.lookup(a.Ticket, "raid/create", []byte(confirmCreateBody)); err == nil {
		t.Fatal("expired confirmation accepted")
	}
	if _, err = c.Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true); err != nil {
		t.Fatal("expired slot not reclaimed", err)
	}
}

func TestRaidConfirmationRejectsEveryInsufficientLevelAndDuplicateBeforeAdmission(t *testing.T) {
	for level, minimum := range map[string]int{"jbod": 2, "raid0": 2, "raid1": 2, "raid5": 3, "raid6": 4, "raid10": 4} {
		reader := legacyFixture()
		manager := execution.New(reader, t.TempDir())
		confirmations := NewRaidConfirmations(manager)
		paths := make([]string, minimum-1)
		for i := range paths {
			paths[i] = "/dev/not-opened-" + string(rune('a'+i))
		}
		body, _ := json.Marshal(map[string]any{"level": level, "devicePaths": paths})
		if _, err := confirmations.Prepare(context.Background(), "raid/create", body, true); err == nil {
			t.Fatal("insufficient members confirmed", level)
		}
		if tasks, err := manager.List(); err != nil || len(tasks) != 0 {
			t.Fatal("invalid preview admitted a task", tasks, err)
		}
	}
	reader := legacyFixture()
	manager := execution.New(reader, t.TempDir())
	confirmations := NewRaidConfirmations(manager)
	if _, err := confirmations.Prepare(context.Background(), "raid/create", []byte(`{"level":"raid1","devicePaths":["/dev/sdb","/dev/sdb"]}`), true); err == nil {
		t.Fatal("duplicate physical member confirmed")
	}
}

func TestGlobalRaidRecoveryRequiresUnmountBeforePreview(t *testing.T) {
	reader := legacyFixture()
	reader.s.Resources = append(reader.s.Resources, inventory.Resource{ID: "active-array", Kind: "md", CurrentPath: "/dev/md9", Mounts: []string{"/mnt/live"}})
	manager := execution.New(reader, t.TempDir())
	_, err := NewRaidConfirmations(manager).Prepare(context.Background(), "raid/autofix", []byte(`{}`), true)
	if err == nil || !strings.Contains(err.Error(), "RAID_AUTOFIX_UNMOUNT_FIRST") {
		t.Fatal(err)
	}
	tasks, listErr := manager.List()
	if listErr != nil || len(tasks) != 0 {
		t.Fatal("preview changed task state", tasks, listErr)
	}
}

func TestRaidPreviewChecksEveryDiskCapacityBeforeAnyMutation(t *testing.T) {
	for _, size := range []string{"33554432", "invalid", ""} {
		reader := legacyFixture()
		if size == "" {
			reader.s.Resources[1].Capacity.BlockBytes = nil
		} else {
			reader.s.Resources[1].Capacity.BlockBytes = &size
		}
		manager := execution.New(reader, t.TempDir())
		_, err := NewRaidConfirmations(manager).Prepare(context.Background(), "raid/create", []byte(confirmCreateBody), true)
		if err == nil || !strings.Contains(err.Error(), "RAID_") {
			t.Fatal("later invalid disk accepted", size, err)
		}
		tasks, listErr := manager.List()
		if listErr != nil || len(tasks) != 0 {
			t.Fatal(tasks, listErr)
		}
	}
}
