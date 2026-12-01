package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func (module *NetworkAuditModule) auditScopeLocked(network string) *NetworkAuditModule {
	if child := module.scopes[network]; child != nil {
		return child
	}
	// A rejected handle cannot load/write the default scope by accident. It has
	// no queue or worker; invalid requests do not grow the root's scope map.
	var rejected error
	if module.closed {
		rejected = errAuditClosed
	} else if network != unassignedLAN && !validRouterContextLAN.MatchString(network) {
		rejected = errors.New("invalid network audit scope")
	} else if len(module.scopes) >= networkAuditScopeLimit {
		rejected = errors.New("network audit scope limit reached")
	}
	if rejected != nil {
		return &NetworkAuditModule{closed: true, scopeError: rejected}
	}
	if module.scopes == nil {
		module.scopes = map[string]*NetworkAuditModule{}
	}
	child := NewNetworkAuditModule(lanStatePath(module.path, network), module.sender)
	child.networkID, child.now, child.persist, child.retryDelay = network, module.now, module.persist, module.retryDelay
	module.scopes[network] = child
	return child
}

// ResumeSavedWebhookDeliveries is the explicit root startup entry point. All
// known and saved scopes are validated before any new worker starts. It must be
// integrated into the execution-lease owner, not called by a read-only page.
func (module *NetworkAuditModule) ResumeSavedWebhookDeliveries() error {
	module.mu.Lock()
	defer module.mu.Unlock()
	if module.closed {
		return errAuditClosed
	}
	if module.networkID != "" {
		return errors.New("saved webhook discovery requires the root owner")
	}
	networks, err := savedAuditNetworks(module.path)
	if err != nil {
		return err
	}
	count := len(module.scopes)
	for _, network := range networks {
		if module.scopes[network] == nil {
			count++
		}
	}
	if count > networkAuditScopeLimit {
		return errors.New("network audit scope limit reached")
	}
	if err := module.prepareWriteLocked(); err != nil {
		return err
	}
	for _, network := range networks {
		module.auditScopeLocked(network)
	}
	var failures []error
	for _, child := range module.scopes {
		child.mu.Lock()
		err := child.prepareWriteLocked()
		child.mu.Unlock()
		if err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) != 0 {
		return errors.Join(failures...)
	}
	module.startWorkerLocked()
	for _, child := range module.scopes {
		child.mu.Lock()
		child.startWorkerLocked()
		child.mu.Unlock()
	}
	return nil
}

// CloseAllWebhookDeliveries must follow HTTP admission drain and actual policy
// producer join. No child can be created after the root is closed.
func (module *NetworkAuditModule) CloseAllWebhookDeliveries() {
	if module == nil {
		return
	}
	module.mu.Lock()
	defer module.mu.Unlock()
	module.closed = true
	module.worker.close()
	for _, child := range module.scopes {
		child.CloseWebhookDelivery()
	}
}

func (module *NetworkAuditModule) WaitAllWebhookDeliveries(ctx context.Context) error {
	if module == nil {
		return nil
	}
	module.mu.Lock()
	closed := module.closed
	children := make([]*NetworkAuditModule, 0, len(module.scopes))
	for _, child := range module.scopes {
		children = append(children, child)
	}
	module.mu.Unlock()
	if !closed {
		return errors.New("webhook root admission is not closed")
	}
	var failures []error
	if err := module.WaitWebhookDelivery(ctx); err != nil {
		failures = append(failures, err)
	}
	for _, child := range children {
		if err := child.WaitWebhookDelivery(ctx); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// Limit directory traversal independently from the number of valid saved LANs.
// ReadDir(-1)/Glob would allocate an input-sized list before checking the limit.
func savedAuditNetworks(path string) ([]string, error) {
	directory, err := os.Open(filepath.Join(filepath.Dir(path), "networks"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	networks := make([]string, 0, networkAuditScopeLimit)
	seen := 0
	for {
		entries, readErr := directory.ReadDir(64)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return nil, readErr
		}
		for _, entry := range entries {
			seen++
			if seen > 1024 {
				return nil, errors.New("network audit directory scan limit reached")
			}
			network := entry.Name()
			if !entry.IsDir() || (network != unassignedLAN && !validRouterContextLAN.MatchString(network)) {
				continue
			}
			info, err := os.Lstat(lanStatePath(path, network))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, errors.New("saved network audit is not a regular file")
			}
			if len(networks) == networkAuditScopeLimit {
				return nil, errors.New("network audit scope limit reached")
			}
			networks = append(networks, network)
		}
		if errors.Is(readErr, io.EOF) {
			return networks, nil
		}
	}
}
