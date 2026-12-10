package types

import "context"

// BankConfigurationAdmin is narrower than tenant ownership and deliberately
// excludes delegated execution, including in-process dispatch on a human's behalf.
// Native HTTP Auth validates the web session and reloads the live user on every request.
func BankConfigurationAdmin(ctx context.Context) bool {
	if ctx == nil || !IsSystemAdminFromContext(ctx) || PrincipalAuthSourceFromContext(ctx) != AuthSourceWeb {
		return false
	}
	p, ok := ctx.Value(PrincipalContextKey).(Principal)
	if !ok || p.Type != PrincipalWebUser || p.ActingVia != "" {
		return false
	}
	if _, key := TenantAPIKeyScopeFromContext(ctx); key {
		return false
	}
	if _, delegated := InternalDispatchFromContext(ctx); delegated {
		return false
	}
	u, ok := ctx.Value(UserContextKey).(*User)
	a := CallerFromContext(ctx)
	return ok && u != nil && u.IsActive && u.IsSystemAdmin && u.ID != "" && u.ID == p.ID && u.ID == a.UserID && u.TenantID != 0 && u.TenantID == a.TenantID
}
