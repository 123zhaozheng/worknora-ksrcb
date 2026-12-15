package bankspace

import (
	"context"
	"strings"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const createToolHandlesSQL = `CREATE TABLE IF NOT EXISTS bank_tool_handles (
	digest varchar(64) primary key,
	binding varchar(64) not null,
	payload text not null,
	expires_at timestamp not null
)`

func requireToolResourceUnavailable(t *testing.T, err error) {
	t.Helper()
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok, "expected resource_unavailable, got %v", err)
	details, ok := appErr.Details.(map[string]string)
	require.True(t, ok)
	require.Equal(t, "resource_unavailable", details["reason"])
}

func TestWebToolHandlesAreRequestScoped(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "个人资料库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	ctx := retrievalWebContext(t, owner, owner.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	issued, err := scope.IssueHandle(ctx, ToolHandleSpec{Kind: ToolHandleLibrary, KBID: kbID}, 0)
	require.NoError(t, err)
	require.NotEmpty(t, issued.Token)
	require.Equal(t, f.clock.Add(DefaultToolHandleTTL).UTC(), issued.ExpiresAt)
	handle, err := scope.ResolveHandle(ctx, issued.Token)
	require.NoError(t, err)
	require.Equal(t, ToolHandleLibrary, handle.Kind)
	require.Equal(t, kbID, handle.KBID)

	nextScope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	_, err = nextScope.ResolveHandle(ctx, issued.Token)
	requireToolResourceUnavailable(t, err)

	f.clock = f.clock.Add(DefaultToolHandleTTL + time.Second)
	_, err = scope.ResolveHandle(ctx, issued.Token)
	requireToolResourceUnavailable(t, err)
}

func TestConnectorToolHandleTTLIsIndependentOfCallDeadline(t *testing.T) {
	f := newToolFixture(t)
	require.NoError(t, f.db.Exec(createToolHandlesSQL).Error)
	owner := f.user("owner", false)
	addToolTenantMember(t, f, owner)
	kbID := f.kb(owner, "独立时限库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, owner, connectionID)
	f.clock = time.Now().UTC().Add(-time.Minute)
	scope, err := f.svc.NewConnectorToolScope(ctx, owner, connectionID, func(context.Context) ([]ToolGrant, error) {
		return []ToolGrant{{
			KBID: kbID, GrantID: "grant-ttl", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments},
		}}, nil
	})
	require.NoError(t, err)
	callDeadline, cancel := context.WithDeadline(ctx, time.Now().UTC().Add(30*time.Second))
	defer cancel()
	issued, err := scope.IssueHandle(callDeadline, ToolHandleSpec{Kind: ToolHandleLibrary, KBID: kbID}, 0)
	require.NoError(t, err)
	require.Equal(t, f.clock.Add(DefaultToolHandleTTL).UTC(), issued.ExpiresAt)
	f.clock = f.clock.Add(2 * time.Minute)
	_, err = scope.ResolveHandle(ctx, issued.Token)
	require.NoError(t, err)
	f.clock = f.clock.Add(DefaultToolHandleTTL)
	_, err = scope.ResolveHandle(ctx, issued.Token)
	requireToolResourceUnavailable(t, err)
}

func TestConnectorToolHandlesSharedHashBatchAndBinding(t *testing.T) {
	f := newToolFixture(t)
	require.NoError(t, f.db.Exec(createToolHandlesSQL).Error)
	owner := f.user("owner", false)
	addToolTenantMember(t, f, owner)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	kbID := f.kb(owner, "个人资料库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	secondKB := f.kb(owner, "第二资料库")
	setToolIndexingStrategy(t, f, secondKB, types.DefaultIndexingStrategy())
	documentID, chunkIDs := addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, owner, connectionID)
	grants := []ToolGrant{
		{
			KBID: kbID, GrantID: "grant-doc", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge, ToolActionReadDocument},
			Modes:   []string{ToolModeKeyword},
		},
		{
			KBID: secondKB, GrantID: "grant-second", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments},
		},
	}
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
	beforeBatch := resolveCalls
	issued, err := scope.IssueHandles(ctx, []ToolHandleBatchItem{
		{Spec: ToolHandleSpec{Kind: ToolHandleDocument, KBID: kbID, DocumentID: documentID, Action: ToolActionReadDocument}},
		{Spec: ToolHandleSpec{Kind: ToolHandleLibrary, KBID: secondKB, Action: ToolActionListDocuments}},
	})
	require.NoError(t, err)
	require.Equal(t, beforeBatch+1, resolveCalls)
	require.Len(t, issued, 2)
	require.NotEqual(t, issued[0].Token, issued[1].Token)
	for _, item := range issued {
		var row struct {
			Digest  string
			Binding string
			Payload string
		}
		require.NoError(t, f.db.Table("bank_tool_handles").
			Select("digest, binding, payload").Where("digest=?", tokenDigest(item.Token)).Take(&row).Error)
		require.Len(t, row.Digest, 64)
		require.Len(t, row.Binding, 64)
		require.NotEqual(t, item.Token, row.Digest)
		require.False(t, strings.Contains(row.Payload, item.Token))
	}

	handle, err := scope.ResolveHandle(ctx, issued[0].Token)
	require.NoError(t, err)
	require.Equal(t, ToolHandleDocument, handle.Kind)
	require.Equal(t, documentID, handle.DocumentID)
	require.Equal(t, 1, handle.DocumentRevision)

	otherService := New(f.db, Options{Now: func() time.Time { return f.clock }})
	otherScope, err := otherService.NewConnectorToolScope(ctx, owner, connectionID, resolve)
	require.NoError(t, err)
	_, err = otherScope.ResolveHandle(ctx, issued[0].Token)
	require.NoError(t, err)

	secondConnection := uuid.NewString()
	secondCtx := connectorToolContext(t, owner, secondConnection)
	secondScope, err := f.svc.NewConnectorToolScope(secondCtx, owner, secondConnection, resolve)
	require.NoError(t, err)
	_, err = secondScope.ResolveHandle(secondCtx, issued[0].Token)
	requireToolResourceUnavailable(t, err)

	updated := f.db.Exec("UPDATE knowledges SET document_revision=? WHERE id=?", 2, documentID)
	require.NoError(t, updated.Error)
	require.Equal(t, int64(1), updated.RowsAffected)
	var storedRevision struct {
		DocumentRevision int
	}
	require.NoError(t, f.db.Table("knowledges").Select("document_revision").Where("id=?", documentID).Take(&storedRevision).Error)
	require.Equal(t, 2, storedRevision.DocumentRevision)
	_, err = scope.ResolveHandle(ctx, issued[0].Token)
	requireToolResourceUnavailable(t, err)

	searchOnlyScope, err := f.svc.NewConnectorToolScope(ctx, owner, connectionID, func(context.Context) ([]ToolGrant, error) {
		return []ToolGrant{{
			KBID: kbID, GrantID: "grant-search-only", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge}, Modes: []string{ToolModeKeyword},
		}}, nil
	})
	require.NoError(t, err)
	_, err = searchOnlyScope.IssueHandle(ctx, ToolHandleSpec{
		Kind: ToolHandleChunk, KBID: kbID, DocumentID: documentID, ChunkID: chunkIDs[0],
	}, 0)
	requireToolResourceUnavailable(t, err)

	summaryKB := f.kb(owner, "摘要库")
	setToolIndexingStrategy(t, f, summaryKB, types.DefaultIndexingStrategy())
	summaryDoc, _ := addToolDocument(t, f, summaryKB, owner.TenantID, types.ChunkTypeSummary)
	summaryScope, err := f.svc.NewConnectorToolScope(ctx, owner, connectionID, func(context.Context) ([]ToolGrant, error) {
		return []ToolGrant{{
			KBID: summaryKB, GrantID: "grant-summary", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
			Actions: []string{ToolActionListDocuments},
		}}, nil
	})
	require.NoError(t, err)
	_, err = summaryScope.IssueHandle(ctx, ToolHandleSpec{
		Kind: ToolHandleDocument, KBID: summaryKB, DocumentID: summaryDoc, Action: ToolActionListDocuments,
	}, 0)
	requireToolResourceUnavailable(t, err)
}
