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
	if types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb {
		return nil, nil, nil
	}
	return d.retrievalScope(ctx, libraries, requested)
}

func (d *shareLookup) ReaderDocumentCount(ctx context.Context, id string) (int64, error) {
	counts, err := documentCounts(d.space.db.WithContext(ctx), []string{id}, nil, types.BankDay(d.space.now()))
	return counts[id], err
}

// bankLevel returns the Web caller's bank level for kbID; any non-Web,
// delegated or mismatched-tenant caller gets nothing.
func (d *shareLookup) bankLevel(ctx context.Context, kbID string, callerTenantID uint64) (Access, error) {
	actor, ok := WebActor(ctx)
	if !ok || actor.TenantID != callerTenantID {
		return Access{}, nil
	}
	return d.space.Effective(ctx, actor.UserID, kbID)
}

func (d *shareLookup) CheckTenantKBPermission(ctx context.Context, kbID string, callerTenantID uint64, role types.TenantRole) (types.OrgMemberRole, bool, error) {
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
