package access

import (
	"context"
	"errors"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// ControlledLookup is the marker read (not user authorization) configured
// by the server for every route exposed in a mixed deployment.
type ControlledLookup interface {
	IsControlled(context.Context, uint64, string) (bool, error)
}

type markerBinding struct{ lookup ControlledLookup }

func WithControlledLookup(ctx context.Context, lookup ControlledLookup) context.Context {
	return context.WithValue(ctx, types.BankControlledLookupContextKey, markerBinding{lookup})
}

func IsControlledKnowledgeBase(ctx context.Context, tenant uint64, kb string) (bool, error) {
	raw := ctx.Value(types.BankControlledLookupContextKey)
	if raw == nil {
		// Only a deployment without configured bank data uses this stock path.
		// Central admission on a bank database must bind the live resolver even
		// if the controlled feature routes are themselves switched off.
		return false, nil
	}
	b, ok := raw.(markerBinding)
	if !ok || b.lookup == nil || tenant == 0 || kb == "" {
		return false, errors.New("controlled scope cannot be verified")
	}
	return b.lookup.IsControlled(ctx, tenant, kb)
}

func OrdinaryKnowledgeBases(ctx context.Context, rows []*types.KnowledgeBase) ([]*types.KnowledgeBase, error) {
	result := make([]*types.KnowledgeBase, 0, len(rows))
	for _, kb := range rows {
		if kb == nil {
			continue
		}
		marked, err := IsControlledKnowledgeBase(ctx, kb.TenantID, kb.ID)
		if err != nil {
			return nil, err
		}
		if !marked {
			result = append(result, kb)
		}
	}
	return result, nil
}

func OrdinarySearchScopes(ctx context.Context, in []types.KnowledgeSearchScope) ([]types.KnowledgeSearchScope, error) {
	allowed := make([]types.KnowledgeSearchScope, 0, len(in))
	for _, scope := range in {
		marked, err := IsControlledKnowledgeBase(ctx, scope.TenantID, scope.KBID)
		if err != nil {
			return nil, err
		}
		if !marked {
			allowed = append(allowed, scope)
		}
	}
	return allowed, nil
}

// AuthorizeKBAccess rejects multi-KB searches whose scope includes a KB
// that the original caller is not entitled to read. Exact upstream grants
// support shared KB/agent execution; other foreign KBs need an organization
// permission check for the caller via KBPermissions, applying the 3-D cap
// (share role + caller's tenant-org role + tenant Viewer cap) introduced
// in Plan 3 of #1303.
//
// Returning NotFound rather than Forbidden avoids leaking the existence
// of unauthorized KB IDs that the caller could not otherwise observe.
// Structured logs record the rejection with the offending kb_id (always
// safe — KB IDs are UUIDs without sensitive content) and the requesting
// tenant for audit.
func AuthorizeKBAccess(
	ctx context.Context,
	shares KBShareLookup,
	kbs []*types.KnowledgeBase,
) error {
	if len(kbs) == 0 {
		return nil
	}

	kbIDs := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		if kb == nil {
			return apperrors.NewNotFoundError("knowledge base not found")
		}
		kbIDs = append(kbIDs, kb.ID)
	}
	if err := types.AuthorizeTenantAPIKeyKnowledgeBases(ctx, kbIDs...); err != nil {
		return err
	}

	requestTenantID := types.CallerFromContext(ctx).TenantID
	permissions := NewKBPermissions(ctx, shares)

	for _, kb := range kbs {
		hasPermission, permErr := permissions.Check(kb.ID, kb.TenantID, types.OrgRoleViewer)
		if permErr != nil {
			logger.ErrorWithFields(ctx, permErr, map[string]interface{}{
				"caller_tenant_id": requestTenantID,
				"kb_tenant_id":     kb.TenantID,
				"kb_id":            kb.ID,
				"reason":           "shared-KB permission lookup failed",
			})
			return apperrors.NewInternalServerError("failed to verify knowledge base access")
		}
		if !hasPermission {
			logger.WarnWithFields(ctx, logger.Fields{
				"caller_tenant_id": requestTenantID,
				"kb_tenant_id":     kb.TenantID,
				"kb_id":            kb.ID,
				"reason":           "tenant lacks viewer permission for foreign-tenant KB",
			}, "search scope rejected: unauthorized foreign-tenant KB")
			return apperrors.NewNotFoundError("knowledge base not found")
		}
		marked, err := IsControlledKnowledgeBase(ctx, kb.TenantID, kb.ID)
		if err != nil {
			return apperrors.NewServiceUnavailableError("cannot verify knowledge base classification")
		}
		if marked {
			return apperrors.NewNotFoundError("knowledge base not found")
		}
	}
	return nil
}
