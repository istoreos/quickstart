package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/digineo/go-uci"
)

func accessBindingsNeedCommit(ctx context.Context) (bool, error) {
	dir := deviceRestrictionConfigDir()
	if _, err := os.Stat(filepath.Join(dir, "firewall")); os.IsNotExist(err) {
		return false, nil
	}
	tree := uci.NewTree(dir)
	if err := tree.LoadConfig("firewall", true); err != nil {
		return false, err
	}
	return bindDeviceAccessRules(ctx, tree)
}

// The same compiler serves startup, network rebinding and quota recovery.
// An unchanged binding performs no write or service reload.
func reconcileDeviceAccessBindings(ctx context.Context) error {
	ctx, release, err := lockNetworkConfiguration(ctx, deviceRestrictionConfigDir())
	if err != nil {
		return err
	}
	defer release()
	changed, err := accessBindingsNeedCommit(ctx)
	if err != nil || !changed {
		return err
	}
	store := &systemDevicePolicyStore{}
	backup, err := store.Backup(ctx, "access")
	if err != nil {
		return err
	}
	if err = writeDeviceAccessPolicyBatchAt(ctx, deviceRestrictionConfigDir(), nil); err == nil {
		err = deviceAccessRestrictionApply(ctx)
	}
	if err != nil {
		if restoreErr := store.Restore(ctx, backup); restoreErr != nil {
			return &networkRecoveryError{fmt.Errorf("access binding recovery_required: %v; %v", err, restoreErr)}
		}
	}
	return err
}

// Called by serve, not by constructors or HTTP reads. One worker keeps saved
// pauses scoped even when there is no quota, group, browser or access change.
func (backend *ServiceBackend) StartLANPolicyReconciliation(ctx context.Context) error {
	resolver := backend.lanScopeModule()
	return backend.startLANPolicyReconciliation(ctx, func(cycle context.Context) error {
		return reconcileDeviceAccessBindings(context.WithValue(cycle, lanScopeResolverKey{}, resolver))
	})
}
func (backend *ServiceBackend) startLANPolicyReconciliation(ctx context.Context, reconcile func(context.Context) error) error {
	backend.accessBindingsOnce.Do(func() {
		lastError := ""
		run := func() error {
			cycle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			err := reconcile(cycle)
			cancel()
			message := ""
			if err != nil {
				message = err.Error()
			}
			if message != "" && message != lastError {
				l.Warnln("restore LAN access bindings:", message)
			}
			lastError = message
			return err
		}
		first := make(chan struct{})
		started := backend.accessBindingsWorker.start(func(stop <-chan struct{}) {
			if ctx.Err() != nil || backend.accessBindingsWorker.stopping() {
				backend.accessBindingsStartupErr = errors.New("policy reconciliation closed before startup restore")
				close(first)
				return
			}
			backend.accessBindingsStartupErr = run()
			close(first)
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					if ctx.Err() != nil || backend.accessBindingsWorker.stopping() {
						return
					}
					run()
				}
			}
		})
		// Preserve startup ordering: the first restore finishes before serve
		// admits requests, and is already owned while it runs.
		if started {
			<-first
		} else {
			backend.accessBindingsStartupErr = errors.New("policy reconciliation startup refused")
		}
	})
	return backend.accessBindingsStartupErr
}
