package bankspace

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// shareLookup decorates the native KBShareService: every native permission
// check (KB guards, multi-KB search, chunk / document access) sees
// max(native organization result, bank grant) — contract §4.1/§4.2.
type shareLookup struct {
	interfaces.KBShareService
	space *Service
}

// WrapShares installs bank grants behind the native share hooks.
func WrapShares(native interfaces.KBShareService, space *Service) interfaces.KBShareService {
	if native == nil || space == nil {
		return native
	}
	return &shareLookup{KBShareService: native, space: space}
}

func (d *shareLookup) HybridSearchScope(ctx context.Context, libraries []*types.KnowledgeBase, requested []string) (
	map[string][]string, func([]*types.SearchResult, bool) ([]*types.SearchResult, error), error,
) {
	if types.PrincipalAuthSourceFromContext(ctx) == types.AuthSourceWeb {
		return d.retrievalScope(ctx, libraries, requested)
	}
	if scope, ok := connectorScopeFromContext(ctx); ok {
		if err := scope.validateConnectorCall(ctx); err != nil {
			return nil, nil, err
		}
		return d.connectorRetrievalScope(ctx, scope, libraries, requested)
	}
	return nil, nil, nil
}

func (d *shareLookup) ReaderDocumentCount(ctx context.Context, id string) (int64, error) {
	if scope, ok := connectorScopeFromContext(ctx); ok {
		if err := scope.validateConnectorCall(ctx); err != nil {
			return 0, err
		}
		libraries, err := scope.Libraries(ctx)
		if err != nil {
			return 0, err
		}
		for _, library := range libraries {
			if library.Library.ID != id {
				continue
			}
			if library.Capability.DocumentCount == nil {
				return 0, nil
			}
			return *library.Capability.DocumentCount, nil
		}
		return 0, nil
	}
	db := d.space.db.WithContext(ctx)
	counts, err := documentCounts(db, []string{id}, nil, types.BankDay(d.space.now()), requestPlazaFilter(db, []string{id}).catalog())
	return counts[id], err
}

// bankLevel returns the Web caller's bank level for kbID; any non-Web,
// delegated or mismatched-tenant caller gets nothing.
func (d *shareLookup) bankLevel(ctx context.Context, kbID string, callerTenantID uint64) (Access, error) {
	if scope, ok := connectorScopeFromContext(ctx); ok {
		return d.connectorBankLevel(ctx, scope, kbID, callerTenantID)
	}
	actor, ok := WebActor(ctx)
	if !ok || actor.TenantID != callerTenantID {
		return Access{}, nil
	}
	return d.space.Effective(ctx, actor.UserID, kbID)
}

func (d *shareLookup) connectorBankLevel(ctx context.Context, scope *ToolScope, kbID string, callerTenantID uint64) (Access, error) {
	if err := scope.validateConnectorCall(ctx); err != nil {
		return Access{}, err
	}
	libraries, err := scope.Libraries(ctx)
	if err != nil {
		return Access{}, err
	}
	for _, library := range libraries {
		if library.Library.ID != kbID {
			continue
		}
		if callerTenantID != 0 && callerTenantID != scope.actor.TenantID && callerTenantID != library.Library.TenantID {
			return Access{}, nil
		}
		level := LevelNone
		switch library.Capability.ReadScope {
		case ToolReadScopeContext:
			level = LevelRead
		case ToolReadScopeExcerpt:
			level = LevelSearchOnly
		}
		if level == LevelNone {
			return Access{}, nil
		}
		return Access{Level: level, Watermark: library.Capability.OutputPolicy.WatermarkEnabled()}, nil
	}
	return Access{}, nil
}

func (d *shareLookup) CheckTenantKBPermission(ctx context.Context, kbID string, callerTenantID uint64, role types.TenantRole) (types.OrgMemberRole, bool, error) {
	if scope, ok := connectorScopeFromContext(ctx); ok {
		access, err := d.connectorBankLevel(ctx, scope, kbID, callerTenantID)
		if err != nil {
			return "", false, err
		}
		if access.Level == LevelNone {
			return "", false, nil
		}
		return access.Level.OrgRole(), true, nil
	}
	nativeRole, shared, err := d.KBShareService.CheckTenantKBPermission(ctx, kbID, callerTenantID, role)
	a, bankErr := d.bankLevel(ctx, kbID, callerTenantID)
	if bankErr != nil {
		if err == nil && shared {
			return nativeRole, shared, nil
		}
		return "", false, bankErr
	}
	if a.Level == LevelNone {
		return nativeRole, shared, err
	}
	mapped := a.Level.OrgRole()
	if err != nil || !shared || !nativeRole.IsValid() || mapped.HasPermission(nativeRole) {
		return mapped, true, nil
	}
	return nativeRole, true, nil
}

func (d *shareLookup) HasTenantKBPermission(ctx context.Context, kbID string, callerTenantID uint64, role types.TenantRole, required types.OrgMemberRole) (bool, error) {
	return access.NewKBSharePermissions(ctx, d, callerTenantID, role).Check(kbID, required)
}

func (d *shareLookup) ListSharedKnowledgeBases(ctx context.Context, tenantID uint64, role types.TenantRole) ([]*types.SharedKnowledgeBaseInfo, error) {
	if scope, ok := connectorScopeFromContext(ctx); ok {
		if err := scope.validateConnectorCall(ctx); err != nil {
			return nil, err
		}
		libraries, err := scope.Libraries(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]*types.SharedKnowledgeBaseInfo, 0, len(libraries))
		for _, library := range libraries {
			if tenantID != 0 && tenantID != scope.actor.TenantID && tenantID != library.Library.TenantID {
				continue
			}
			level := LevelNone
			switch library.Capability.ReadScope {
			case ToolReadScopeContext:
				level = LevelRead
			case ToolReadScopeExcerpt:
				level = LevelSearchOnly
			}
			if level == LevelNone {
				continue
			}
			source := library.Library.kbRow
			kb := &types.KnowledgeBase{
				ID: source.ID, Name: source.Name, Description: source.Description, Type: source.Type,
				TenantID: source.TenantID, CreatorID: source.CreatorID, UpdatedAt: source.UpdatedAt,
			}
			out = append(out, &types.SharedKnowledgeBaseInfo{
				KnowledgeBase: kb, Permission: level.OrgRole(), SourceTenantID: source.TenantID, SharedAt: source.UpdatedAt,
			})
		}
		return out, nil
	}
	list, err := d.KBShareService.ListSharedKnowledgeBases(ctx, tenantID, role)
	if err != nil {
		return nil, err
	}
	actor, ok := WebActor(ctx)
	if !ok || actor.TenantID != tenantID {
		return list, nil
	}
	extra, err := d.space.ForeignLibraries(ctx, actor.UserID, LevelSearchOnly)
	if err != nil {
		return nil, err
	}
	index := map[string]int{}
	for i, info := range list {
		if info != nil && info.KnowledgeBase != nil {
			index[info.KnowledgeBase.ID] = i
		}
	}
	for _, x := range extra {
		if x.KB.TenantID == tenantID {
			continue
		}
		mapped := x.Access.Level.OrgRole()
		if i, seen := index[x.KB.ID]; seen {
			if mapped.HasPermission(list[i].Permission) {
				list[i].Permission = mapped
			}
			continue
		}
		list = append(list, &types.SharedKnowledgeBaseInfo{KnowledgeBase: x.KB, Permission: mapped, SourceTenantID: x.KB.TenantID, SharedAt: x.KB.CreatedAt})
	}
	return list, nil
}
