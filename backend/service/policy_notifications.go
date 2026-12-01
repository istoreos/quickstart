package service

import "context"

func (backend *ServiceBackend) ResumePolicyNotifications() error {
	backend.mu.Lock()
	audit := backend.networkAudit
	backend.mu.Unlock()
	if audit == nil {
		return nil
	}
	return audit.ResumeSavedWebhookDeliveries()
}

func (backend *ServiceBackend) ClosePolicyNotifications() {
	backend.mu.Lock()
	audit := backend.networkAudit
	backend.mu.Unlock()
	audit.CloseAllWebhookDeliveries()
}

func (backend *ServiceBackend) WaitPolicyNotifications(ctx context.Context) error {
	backend.mu.Lock()
	audit := backend.networkAudit
	backend.mu.Unlock()
	return audit.WaitAllWebhookDeliveries(ctx)
}
