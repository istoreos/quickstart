package sandboxapp

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
)

func TestPreparationReplaysOnlyVerifiedExistingInternalJournalThenRequiresReadonlyCheck(t *testing.T) {
	for _, mode := range []string{"clean", "pending", "new-format-pending", "unknown-checksum", "external-journal", "filesystem-error", "mount-failed", "unmount-failed", "post-replay-check-failed", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			info := ext4info.Info{State: 1, Checksum: true, InternalJournal: true, JournalNeedsRecovery: mode != "clean"}
			allowFormat := false
			want := []string{"replay", "verify"}
			wantError := false
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "clean":
				want = []string{"verify"}
			case "new-format-pending":
				allowFormat = true
				want = nil
				wantError = true
			case "unknown-checksum":
				info.Checksum = false
				want = nil
				wantError = true
			case "external-journal":
				info.InternalJournal = false
				want = nil
				wantError = true
			case "filesystem-error":
				info.State = 3
				want = nil
				wantError = true
			case "mount-failed", "unmount-failed":
				want = []string{"replay"}
				wantError = true
			case "post-replay-check-failed":
				wantError = true
			case "canceled":
				cancel()
				want = nil
				wantError = true
			}
			var calls []string
			err := verifyForPreparation(ctx, info, allowFormat, func(context.Context) error {
				calls = append(calls, "replay")
				if mode == "mount-failed" || mode == "unmount-failed" {
					return errors.New(mode)
				}
				return nil
			}, func(context.Context) error {
				calls = append(calls, "verify")
				if mode == "post-replay-check-failed" {
					return errors.New(mode)
				}
				return nil
			})
			if !reflect.DeepEqual(calls, want) || (err != nil) != wantError {
				t.Fatalf("calls=%v want=%v error=%v", calls, want, err)
			}
		})
	}
}
