package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The lease must already be held. A crash may leave a Rust transaction between
// config application and runtime/audit checkpoints; Go cannot infer its phase.
// Keep every producer and HTTP request out until Rust explicitly recovers it.
var ErrRustPolicyRecoveryRequired = errors.New("Rust policy transaction requires recovery")

func CheckPolicyTakeover() error {
	return errors.Join(checkPolicyTakeoverAt(filepath.Dir(defaultTrafficInsightsPath)), checkPolicyTakeoverAt(deviceRestrictionConfigDir()))
}
func checkPolicyTakeoverAt(root string) error {
	for _, name := range []string{".quickstart-policy.transaction", ".quickstart-policy.transaction.pending"} {
		_, err := os.Lstat(filepath.Join(root, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: inspect policy recovery marker: %v", ErrRustPolicyRecoveryRequired, err)
		}
		return ErrRustPolicyRecoveryRequired
	}
	return nil
}
