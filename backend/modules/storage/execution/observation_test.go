package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func TestOwnerObservationCompletesUnknownResultWithoutReplayingOrRewritingFailure(t *testing.T) {
	for _, state := range []string{"queued", "running", "interrupted", "failed", "succeeded"} {
		t.Run(state, func(t *testing.T) {
			reader, request := fixture()
			manager := New(reader, t.TempDir())
			p := plan(t, manager, request)
			task := Task{ID: hash("observation-original"), Digest: hash(p.Request), State: state, Plan: p, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), Steps: []StepResult{{Name: "original effect", State: "unknown"}}}
			if err := manager.save(task); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(task)
			restored := New(reader, manager.dir)
			calls := 0
			verify := func(ctx context.Context, _ Plan) (json.RawMessage, bool, error) {
				calls++
				if !lease.Held(ctx) {
					t.Fatal("observation lost host lease")
				}
				return json.RawMessage(`{"verified":true}`), true, nil
			}
			if _, err := restored.ReconcileObserved(context.Background(), task.ID, "foreign-action", verify); err == nil || calls != 0 {
				t.Fatal("foreign owner reached verification", err)
			}
			result, err := restored.ReconcileObserved(context.Background(), task.ID, request.Action, verify)
			if err != nil {
				t.Fatal(err)
			}
			if state == "failed" || state == "succeeded" {
				after, _ := json.Marshal(result)
				if calls != 0 || !bytes.Equal(before, after) {
					t.Fatal("terminal history rewritten", state)
				}
				return
			}
			if result.State != "succeeded" || calls != 1 || string(result.Response) != `{"verified":true}` || result.Steps[0].State != "unknown" || result.Steps[len(result.Steps)-1].State != "succeeded" {
				t.Fatal(result, calls)
			}
			if _, err = restored.ReconcileObserved(context.Background(), task.ID, request.Action, verify); err != nil || calls != 1 {
				t.Fatal("completed observation replayed", err, calls)
			}
		})
	}
}
