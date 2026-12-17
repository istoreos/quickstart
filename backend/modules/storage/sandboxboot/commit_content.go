package sandboxboot

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func commitRunningNamespace(raw []byte) error {
	overlay, err := inventory.InspectRootOverlay(raw)
	if err != nil {
		return err
	}
	if overlay.Upper != "/ext_overlay/upper" || overlay.Work != "/ext_overlay/work" || overlay.Lower != "/overlay/upper:/" {
		return errors.New("ROOT_COMMIT_SOURCE_VIEW_UNSUPPORTED")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[4] != "/" {
			continue
		}
		for _, field := range fields {
			for _, option := range strings.Split(field, ",") {
				if option == "userxattr" || option == "redirect_dir=on" || option == "metacopy=on" || option == "index=on" || option == "nfs_export=on" || option == "volatile" {
					return errors.New("ROOT_COMMIT_OVERLAY_FEATURE_UNSUPPORTED")
				}
			}
		}
	}
	return nil
}

// Full bounded admission scan, with no staging/copy operation. The immutable
// owner repeats it after shutdown and never trusts a live source snapshot.
func CheckCommitContent(ctx context.Context) error {
	if !lease.Held(ctx) {
		return errors.New("ROOT_COMMIT_HOST_LEASE_REQUIRED")
	}
	if err := CheckCommitOverlayProfile(); err != nil {
		return err
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	if err = commitRunningNamespace(raw); err != nil {
		return err
	}
	base, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return err
	}
	defer base.Close()
	root, err := appmount.Open("/ext_overlay/upper", false)
	if err != nil {
		return err
	}
	defer root.Close()
	budget := &commitBudget{}
	a, err := scanCommitTree(ctx, base, "trusted.overlay.", budget)
	if err != nil {
		return &CommitBaseContentError{Err: err}
	}
	b, err := scanCommitTree(ctx, root, "trusted.overlay.", budget)
	if err != nil {
		return err
	}
	if err = commitCheckParents(a.root, b.root); err != nil {
		return err
	}
	return commitHeadroom(base, budget)
}

// Keeps base-layer attribution separate from a node in the current sandbox.
type CommitBaseContentError struct{ Err error }

func (e *CommitBaseContentError) Error() string { return e.Err.Error() }
func (e *CommitBaseContentError) Unwrap() error { return e.Err }
