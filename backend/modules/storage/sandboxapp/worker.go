package sandboxapp

import (
	"context"
	"time"
)

// Run belongs to the backend lifecycle, independently of status polling. An
// absent association creates neither control state nor a task lease.
func (n Service) Run(ctx context.Context, report func(error)) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := n.Reconcile(attempt)
		cancel()
		if err != nil && ctx.Err() == nil && report != nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
