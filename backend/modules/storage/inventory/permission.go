package inventory

import "context"

type writeAccessKey struct{}

func WithWriteAccess(ctx context.Context, allowed bool) context.Context {
	return context.WithValue(ctx, writeAccessKey{}, allowed)
}

// Permission is applied to a copy, never cached across accounts. A handler that
// was not reached through the authenticated boundary cannot infer write access.
func ForRequest(ctx context.Context, s Snapshot) Snapshot {
	s = clone(s)
	allowed, _ := ctx.Value(writeAccessKey{}).(bool)
	cap := Capability{Feature: "authorization", State: "ready", Message: "当前会话获准管理存储", SampledAt: timestamp()}
	if !allowed {
		cap.State = "forbidden"
		cap.ReasonCode = "PERMISSION_DENIED"
		cap.Message = "当前会话仅可查看存储"
		for i := range s.Resources {
			s.Resources[i].Operations = blocked("PERMISSION_DENIED", "当前会话无存储操作权限")
		}
	}
	s.Capabilities = append(s.Capabilities, cap)
	s.CapabilityRevision = digest([]string{s.CapabilityRevision, cap.State})
	return s
}
