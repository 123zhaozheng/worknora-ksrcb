package bankspace

import (
	"context"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func addToolTenantMember(t *testing.T, f *fixture, actor Actor) {
	t.Helper()
	member := types.TenantMember{
		UserID: actor.UserID, TenantID: actor.TenantID, Role: types.TenantRoleContributor,
		Status: types.TenantMemberStatusActive, JoinedAt: f.clock, CreatedAt: f.clock, UpdatedAt: f.clock,
	}
	require.NoError(t, f.db.Create(&member).Error)
}

func connectorToolContext(t *testing.T, actor Actor, connectionID string) context.Context {
	t.Helper()
	ctx := types.WithCaller(t.Context(), types.Caller{
		TenantID: actor.TenantID, UserID: actor.UserID, Role: types.TenantRoleContributor,
	})
	ctx = types.WithExecutionTenant(ctx, actor.TenantID)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: ToolConnectorPrincipalType, ID: connectionID})
	return types.WithPrincipalAuthSource(ctx, ToolConnectorAuthSource)
}

func TestConnectorToolScopeIdentityBoundaries(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	addToolTenantMember(t, f, owner)
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, owner, connectionID)
	resolve := func(context.Context) ([]ToolGrant, error) { return nil, nil }

	scope, err := f.svc.NewConnectorToolScope(ctx, owner, connectionID, resolve)
	require.NoError(t, err)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	require.Empty(t, libraries)

	forgedWeb := retrievalWebContext(t, owner, owner.TenantID)
	_, err = f.svc.NewConnectorToolScope(forgedWeb, owner, connectionID, resolve)
	require.ErrorIs(t, err, ErrForbidden)

	apiKey := types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{
		KeyID: 1, Name: "key", ScopeType: types.APIKeyScopeTenant,
	})
	_, err = f.svc.NewConnectorToolScope(apiKey, owner, connectionID, resolve)
	require.ErrorIs(t, err, ErrForbidden)

	nativeMCP := types.WithCaller(t.Context(), types.Caller{
		TenantID: owner.TenantID, UserID: owner.UserID, Role: types.TenantRoleContributor,
	})
	nativeMCP = types.WithPrincipal(nativeMCP, types.Principal{Type: types.PrincipalMCPEndpoint, ID: connectionID})
	nativeMCP = types.WithPrincipalAuthSource(nativeMCP, types.AuthSourceMCPEndpoint)
	_, err = f.svc.NewConnectorToolScope(nativeMCP, owner, connectionID, resolve)
	require.ErrorIs(t, err, ErrForbidden)

	wrongConnection := connectorToolContext(t, owner, uuid.NewString())
	_, err = f.svc.NewConnectorToolScope(wrongConnection, owner, connectionID, resolve)
	require.ErrorIs(t, err, ErrForbidden)

	_, err = f.svc.NewWebToolScope(ctx, owner, "all")
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.svc.NewWebToolScope(apiKey, owner, "all")
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.svc.NewWebToolScope(retrievalWebContext(t, owner, owner.TenantID), Actor{
		TenantID: owner.TenantID, UserID: uuid.NewString(),
	}, "all")
	require.ErrorIs(t, err, ErrForbidden)
}

func TestConnectorToolScopeLiveRecheckAndUpperBound(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	addToolTenantMember(t, f, owner)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "个人资料库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	otherKB := f.kb(owner, "后授权资料库")
	addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, owner, connectionID)
	grants := []ToolGrant{{
		KBID: kbID, GrantID: "grant-1", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
		Actions: []string{
			ToolActionListDocuments, ToolActionSearchKnowledge, ToolActionReadDocument,
			ToolActionAddDocument, ToolActionUpdateDocument,
		},
		Modes: []string{ToolModeHybrid, ToolModeSemantic, ToolModeKeyword, ToolModeLiteral}, AllowRerank: true,
	}}
	resolveCalls := 0
	resolve := func(context.Context) ([]ToolGrant, error) {
		resolveCalls++
		out := make([]ToolGrant, 0, len(grants))
		for _, grant := range grants {
			out = append(out, cloneToolGrant(grant))
		}
		return out, nil
	}
	scope, err := f.svc.NewConnectorToolScope(ctx, owner, connectionID, resolve)
	require.NoError(t, err)
	require.Equal(t, 1, resolveCalls)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	require.Len(t, libraries, 1)
	library := findToolLibrary(t, libraries, kbID)
	require.Equal(t, ToolGrantKindPersonal, library.Capability.ScopeKind)
	require.Equal(t, []string{
		ToolActionListDocuments, ToolActionSearchKnowledge, ToolActionReadDocument,
		ToolActionAddDocument, ToolActionUpdateDocument,
	}, library.Capability.AllowedActions)
	require.Equal(t, []string{ToolModeHybrid, ToolModeSemantic, ToolModeKeyword, ToolModeLiteral}, library.Capability.AvailableModes)
	require.Equal(t, ToolReadScopeContext, library.Capability.ReadScope)
	require.NotNil(t, library.Capability.DocumentCount)
	require.Equal(t, int64(1), *library.Capability.DocumentCount)
	require.True(t, library.Grant.AllowRerank)
	require.Equal(t, "grant-1", library.Grant.GrantID)
	require.Equal(t, 2, resolveCalls)

	grants = []ToolGrant{
		{
			KBID: kbID, GrantID: "grant-1", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments, ToolActionReadDocument, ToolActionUpdateDocument},
		},
		{
			KBID: otherKB, GrantID: "grant-other", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments},
		},
	}
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	require.Len(t, libraries, 1)
	library = findToolLibrary(t, libraries, kbID)
	require.Equal(t, []string{ToolActionListDocuments, ToolActionReadDocument, ToolActionUpdateDocument}, library.Capability.AllowedActions)
	require.Empty(t, library.Capability.AvailableModes)
	require.False(t, library.Grant.AllowRerank)

	grants = grants[1:]
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	require.Empty(t, libraries)

	foreignKB := f.kb(owner, "无授权库")
	foreignCtx := retrievalWebContext(t, owner, owner.TenantID)
	foreignScope, err := f.svc.NewWebToolScope(foreignCtx, owner, "all")
	require.NoError(t, err)
	foreignLibraries, err := foreignScope.Libraries(foreignCtx)
	require.NoError(t, err)
	require.NotEmpty(t, foreignLibraries)
	otherOwner := f.user("other", false)
	addToolTenantMember(t, f, otherOwner)
	otherConnection := uuid.NewString()
	otherCtx := connectorToolContext(t, otherOwner, otherConnection)
	_, err = f.svc.NewConnectorToolScope(otherCtx, otherOwner, otherConnection, func(context.Context) ([]ToolGrant, error) {
		return []ToolGrant{{
			KBID: foreignKB, GrantID: "fake", Kind: ToolGrantKindPersonal, TenantID: otherOwner.TenantID,
			Actions: []string{ToolActionListDocuments},
		}}, nil
	})
	require.ErrorIs(t, err, ErrForbidden)
}

func TestConnectorPublishedRequiresReadAndExitsOnDowngrade(t *testing.T) {
	f := newToolFixture(t)
	publisher, reader := f.user("publisher", false), f.user("reader", false)
	addToolTenantMember(t, f, reader)
	setToolScopedEngines(t, f, publisher.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(publisher, "已发布库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	addToolDocument(t, f, kbID, publisher.TenantID, types.ChunkTypeText)
	grantID := uuid.NewString()
	require.NoError(t, f.db.Create(&grantRow{
		ID: grantID, KBID: kbID, OwnerTenantID: publisher.TenantID, SubjectType: SubjectUser,
		SubjectID: reader.UserID, Level: LevelSearchOnly, CreatedBy: publisher.UserID, CreatedAt: f.clock,
	}).Error)
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, reader, connectionID)
	resolve := func(context.Context) ([]ToolGrant, error) {
		return []ToolGrant{{
			KBID: kbID, GrantID: "published-grant", Kind: ToolGrantKindPublished, TenantID: reader.TenantID,
			Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge, ToolActionReadDocument},
			Modes:   []string{ToolModeKeyword},
		}}, nil
	}
	scope, err := f.svc.NewConnectorToolScope(ctx, reader, connectionID, resolve)
	require.NoError(t, err)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	require.Empty(t, libraries)

	require.NoError(t, f.db.Model(&grantRow{}).Where("id=?", grantID).Update("level", LevelRead).Error)
	scope, err = f.svc.NewConnectorToolScope(ctx, reader, connectionID, resolve)
	require.NoError(t, err)
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	published := findToolLibrary(t, libraries, kbID)
	require.Equal(t, []string{ToolModeKeyword}, published.Capability.AvailableModes)
	require.Equal(t, ToolReadScopeContext, published.Capability.ReadScope)

	require.NoError(t, f.db.Model(&grantRow{}).Where("id=?", grantID).Update("level", LevelSearchOnly).Error)
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	require.Empty(t, libraries)

	// Directory counts use connector read scope, not the weaker employee
	// catalog privilege. A later file is outside this approved batch.
	f.grant(kbID, publisher, SubjectPlaza, plazaSubjectID, LevelRead, true, false)
	addToolDocument(t, f, kbID, publisher.TenantID, types.ChunkTypeText)
	scope, err = f.svc.NewConnectorToolScope(ctx, reader, connectionID, resolve)
	require.NoError(t, err)
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	n := findToolLibrary(t, libraries, kbID).Capability.DocumentCount
	require.NotNil(t, n)
	require.EqualValues(t, 1, *n)
}

func TestToolLibraryPagingPriorityAndCursor(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	ids := make([]string, 0, 50)
	for index := 0; index < 50; index++ {
		ids = append(ids, f.kb(owner, "资料库-"+twoDigits(index)))
	}
	ctx := retrievalWebContext(t, owner, owner.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	first, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, first.Items, 10)
	require.True(t, first.HasMore)
	require.NotEmpty(t, first.NextCursor)
	require.Equal(t, ids[0], first.Items[0].Library.ID)

	second, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Limit: 10, Cursor: first.NextCursor})
	require.NoError(t, err)
	require.Len(t, second.Items, 10)
	require.Equal(t, ids[10], second.Items[0].Library.ID)
	secondAgain, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Limit: 10, Cursor: first.NextCursor})
	require.NoError(t, err)
	for index := range second.Items {
		require.Equal(t, second.Items[index].Library.ID, secondAgain.Items[index].Library.ID)
	}

	third, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Limit: 20, Cursor: second.NextCursor})
	require.NoError(t, err)
	require.Len(t, third.Items, 20)
	last, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Limit: 20, Cursor: third.NextCursor})
	require.NoError(t, err)
	require.Len(t, last.Items, 10)
	require.False(t, last.HasMore)
	require.Empty(t, last.NextCursor)

	priority, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Limit: 5, Priority: []string{ids[25], ids[3]}})
	require.NoError(t, err)
	require.Equal(t, ids[25], priority.Items[0].Library.ID)
	require.Equal(t, ids[3], priority.Items[1].Library.ID)
	require.Equal(t, ids[0], priority.Items[2].Library.ID)

	keyword, err := scope.LibrariesPage(ctx, ToolLibraryQuery{Keyword: "25"})
	require.NoError(t, err)
	require.Len(t, keyword.Items, 1)
	require.Equal(t, ids[25], keyword.Items[0].Library.ID)

	addToolTenantMember(t, f, owner)
	connectionID := uuid.NewString()
	connectorCtx := connectorToolContext(t, owner, connectionID)
	grants := make([]ToolGrant, 0, len(ids))
	for index, id := range ids {
		grants = append(grants, ToolGrant{
			KBID: id, GrantID: "grant-" + twoDigits(index), Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments},
		})
	}
	connectorScope, err := f.svc.NewConnectorToolScope(connectorCtx, owner, connectionID, func(context.Context) ([]ToolGrant, error) {
		return grants, nil
	})
	require.NoError(t, err)
	page, err := connectorScope.LibrariesPage(connectorCtx, ToolLibraryQuery{Limit: 20})
	require.NoError(t, err)
	require.Len(t, page.Items, 20)
	require.True(t, page.HasMore)
	pageTwo, err := connectorScope.LibrariesPage(connectorCtx, ToolLibraryQuery{Limit: 20, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.Len(t, pageTwo.Items, 20)
	pageThree, err := connectorScope.LibrariesPage(connectorCtx, ToolLibraryQuery{Limit: 20, Cursor: pageTwo.NextCursor})
	require.NoError(t, err)
	require.Len(t, pageThree.Items, 10)
	require.False(t, pageThree.HasMore)
}

func twoDigits(value int) string {
	return string([]byte{'0' + byte(value/10), '0' + byte(value%10)})
}

func TestConnectorRetrievalScopeRechecksBeforeReview(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	addToolTenantMember(t, f, owner)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "检索库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	otherKB := f.kb(owner, "未授权库")
	documentID, chunkIDs := addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, owner, connectionID)
	grants := []ToolGrant{{
		KBID: kbID, GrantID: "grant-search", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
		Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge, ToolActionReadDocument},
		Modes:   []string{ToolModeKeyword},
	}}
	scope, err := f.svc.NewConnectorToolScope(ctx, owner, connectionID, func(context.Context) ([]ToolGrant, error) {
		out := make([]ToolGrant, 0, len(grants))
		for _, grant := range grants {
			out = append(out, cloneToolGrant(grant))
		}
		return out, nil
	})
	require.NoError(t, err)
	scopedCtx, err := scope.WithContext(ctx)
	require.NoError(t, err)
	lookup := WrapShares(&retrievalShares{}, f.svc).(*shareLookup)
	libraries := []*types.KnowledgeBase{{ID: kbID, TenantID: owner.TenantID}}
	documents, review, err := lookup.HybridSearchScope(scopedCtx, libraries, nil)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{kbID: {documentID}}, documents)
	require.NotNil(t, review)
	hits := []*types.SearchResult{{
		ID: chunkIDs[0], KnowledgeID: documentID, KnowledgeBaseID: kbID, Content: "办理业务须核验原始材料。",
		KnowledgeTitle: "业务材料", ContentRevision: 1, MatchType: types.MatchTypeKeywords,
	}}
	results, err := review(hits, true)
	require.NoError(t, err)
	require.Len(t, results, 1)

	_, _, err = lookup.HybridSearchScope(scopedCtx, []*types.KnowledgeBase{{ID: otherKB, TenantID: owner.TenantID}}, nil)
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok)
	details, ok := appErr.Details.(map[string]string)
	require.True(t, ok)
	require.Equal(t, "resource_unavailable", details["reason"])

	grants = nil
	results, err = review(hits, true)
	require.NoError(t, err)
	require.Empty(t, results)

	apiKeyCtx := types.WithTenantAPIKeyScope(scopedCtx, types.TenantAPIKeyScope{
		KeyID: 2, Name: "key", ScopeType: types.APIKeyScopeTenant,
	})
	_, _, err = lookup.HybridSearchScope(apiKeyCtx, libraries, nil)
	require.ErrorIs(t, err, ErrForbidden)
}
