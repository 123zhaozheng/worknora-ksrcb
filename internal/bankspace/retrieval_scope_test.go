package bankspace

import (
	"context"
	"errors"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type retrievalShares struct {
	interfaces.KBShareService
	viewer Actor
	shared string
	err    error
}

func (shares *retrievalShares) CheckTenantKBPermission(_ context.Context, kb string, tenant uint64, role types.TenantRole) (types.OrgMemberRole, bool, error) {
	if shares.err != nil {
		return "", false, shares.err
	}
	if tenant == shares.viewer.TenantID && role == types.TenantRoleContributor && kb == shares.shared {
		return types.OrgRoleViewer, true, nil
	}
	return "", false, nil
}

func retrievalWebContext(t *testing.T, actor Actor, tenant uint64) context.Context {
	t.Helper()
	ctx := types.WithCaller(t.Context(), types.Caller{UserID: actor.UserID, TenantID: actor.TenantID, Role: types.TenantRoleContributor})
	ctx = types.WithExecutionTenant(ctx, tenant)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func TestBankRetrievalScope(t *testing.T) {
	fixture := newFixture(t)
	require.NoError(t, fixture.db.AutoMigrate(&types.Chunk{}))
	owner, employee := fixture.user("owner", false), fixture.user("employee", false)
	shared := &types.KnowledgeBase{ID: fixture.kb(owner, "汇兑业务"), TenantID: owner.TenantID}
	private := &types.KnowledgeBase{ID: fixture.kb(owner, "个人记录"), TenantID: owner.TenantID}
	libraries := []*types.KnowledgeBase{shared, private}
	native := &retrievalShares{viewer: employee, shared: shared.ID}
	lookup := WrapShares(native, fixture.svc).(*shareLookup)
	ctx := retrievalWebContext(t, employee, owner.TenantID)
	doc := &types.Knowledge{KnowledgeBaseID: shared.ID, TenantID: owner.TenantID, Title: "汇兑流程",
		Type: types.KnowledgeTypeManual, ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled",
		DocumentControl: types.DocumentControl{DocumentState: types.DocApproved, ValidThrough: types.BankDay(fixture.clock)}}
	require.NoError(t, doc.SetManualMetadata(types.NewManualKnowledgeMetadata("汇兑流程。", "publish", 1)))
	require.NoError(t, fixture.db.Create(doc).Error)
	var hits []*types.SearchResult
	for pos := range 3 {
		chunk := types.Chunk{ID: uuid.NewString(), TenantID: owner.TenantID, KnowledgeBaseID: shared.ID, KnowledgeID: doc.ID,
			ChunkType: types.ChunkTypeText, Content: "汇兑须复核。", IsEnabled: true, IndexStatus: "ready", SeqID: int64(pos + 1)}
		require.NoError(t, fixture.db.Create(&chunk).Error)
		hits = append(hits, &types.SearchResult{
			ID: chunk.ID, KnowledgeID: doc.ID, KnowledgeBaseID: shared.ID,
			Content:        chunk.Content + "[附件](/api/files/1) ![图](bucket://file) https://example.invalid/file " + strings.Repeat("乙", 300),
			KnowledgeTitle: doc.Title, KnowledgeFilename: "original.md", KnowledgeSource: "https://example.invalid",
			KnowledgeDescription: "全文说明", MatchedContent: "全文", ImageInfo: "原图", ChunkMetadata: types.JSON(`{"url":"original"}`),
			Metadata: map[string]string{"body": "全文"}, EvidenceHandles: []string{"原文"}, ContentRevision: chunk.ContentRevision,
		})
	}
	hits[2].MatchType = types.MatchTypeNearByChunk
	ids, review, err := lookup.HybridSearchScope(ctx, libraries, nil)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{shared.ID: {doc.ID}}, ids)
	results, err := review(hits, true)
	require.NoError(t, err)
	require.Equal(t, hits, results)
	require.NoError(t, fixture.db.Create(&Governance{KBID: shared.ID, TenantID: owner.TenantID, Revision: 1,
		Classification: true, Sensitive: true, Output: true, RestrictDownload: true, RestrictPrint: true, Watermark: true}).Error)
	fixture.svc.shares = native
	access, err := fixture.svc.MyAccess(ctx, employee, shared.ID)
	require.NoError(t, err)
	require.True(t, access.CanPreview && access.Watermark && access.ParsedOnly)
	require.False(t, access.CanManage || access.CanGovern || access.CanPrint || access.CanDownload)
	notices, err := fixture.svc.documentNotices(ctx, employee, shared.ID, []string{doc.ID}, false)
	require.NoError(t, err)
	require.NotNil(t, notices[doc.ID].Classification)
	require.Nil(t, notices[doc.ID].Sensitive)
	_, err = fixture.svc.governanceSettings(ctx, employee, shared.ID)
	require.ErrorIs(t, err, ErrForbidden)
	results, err = review(hits, true)
	require.NoError(t, err)
	require.Len(t, results, len(hits))
	require.Equal(t, hits[0].Content, results[0].Content)
	require.Empty(t, results[0].KnowledgeSource)
	require.Empty(t, results[0].EvidenceHandles)
	require.NotEmpty(t, hits[0].EvidenceHandles)

	native.shared = ""
	_, err = fixture.svc.MyAccess(ctx, employee, shared.ID)
	require.ErrorIs(t, err, ErrForbidden)
	results, err = review(hits, true)
	require.NoError(t, err)
	require.Empty(t, results)
	fixture.grant(shared.ID, owner, SubjectUser, employee.UserID, LevelSearchOnly, false, false)
	ids, review, err = lookup.HybridSearchScope(ctx, libraries, []string{doc.ID})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{shared.ID: {doc.ID}}, ids)
	candidates, err := review(hits, false)
	require.NoError(t, err)
	require.Len(t, candidates, 2)
	results, err = review(hits, true)
	require.NoError(t, err)
	require.Len(t, results, 1)
	hit := results[0]
	require.Equal(t, hits[0].ID, hit.ID)
	require.Equal(t, doc.Title, hit.KnowledgeTitle)
	require.Len(t, []rune(hit.Content), 200)
	require.Contains(t, hit.Content, "汇兑须复核。附件")
	for _, address := range []string{"/api/", "bucket:", "example.invalid"} {
		require.NotContains(t, hit.Content, address)
	}
	require.Empty(t, hit.KnowledgeSource)
	require.Empty(t, hit.KnowledgeFilename)
	require.Empty(t, hit.KnowledgeDescription)
	require.Empty(t, hit.MatchedContent)
	require.Empty(t, hit.ImageInfo)
	require.Empty(t, hit.Metadata)
	require.Empty(t, hit.ChunkMetadata)
	require.Empty(t, hit.EvidenceHandles)
	require.Equal(t, "original.md", hits[0].KnowledgeFilename)

	fixture.clock = fixture.clock.AddDate(0, 0, 1)
	results, err = review(hits, true)
	require.NoError(t, err)
	require.Empty(t, results)
	fixture.clock = fixture.clock.AddDate(0, 0, -1)
	require.NoError(t, fixture.db.Model(&types.User{}).Where("id=?", employee.UserID).Update("is_active", false).Error)
	results, err = review(hits, true)
	require.NoError(t, err)
	require.Empty(t, results)
}

func TestBankRetrievalScopeLimits(t *testing.T) {
	fixture := newFixture(t)
	require.NoError(t, fixture.db.AutoMigrate(&types.Chunk{}))
	require.NoError(t, fixture.db.Exec("CREATE INDEX retrieval_chunks ON chunks(tenant_id, knowledge_id)").Error)
	owner := fixture.user("owner", false)
	base := &types.KnowledgeBase{ID: fixture.kb(owner, "服务手册"), TenantID: owner.TenantID}
	libraries := []*types.KnowledgeBase{base}
	native := &retrievalShares{}
	lookup := WrapShares(native, fixture.svc).(*shareLookup)
	ctx := retrievalWebContext(t, owner, owner.TenantID)
	require.NoError(t, fixture.db.Exec(`WITH RECURSIVE seq(num) AS (
		SELECT 1 UNION ALL SELECT num+1 FROM seq WHERE num < ?)
		INSERT INTO knowledges(id,tenant_id,knowledge_base_id,title,type,parse_status,enable_status,custom_metadata)
		SELECT 'doc-'||num,?,?,'业务指引'||num,'file','completed','enabled','{}' FROM seq`,
		maxRetrievalDocuments+1, owner.TenantID, base.ID).Error)
	require.NoError(t, fixture.db.Exec(`INSERT INTO chunks(id,seq_id,tenant_id,knowledge_base_id,knowledge_id,
		content,chunk_type,is_enabled,index_status) SELECT 'chunk-'||id,rowid,tenant_id,knowledge_base_id,id,
		'办理业务请提供有效证件。','text',TRUE,'ready' FROM knowledges`).Error)

	assertError := func(err error, reason string) {
		t.Helper()
		appErr, ok := apperrors.IsAppError(err)
		require.True(t, ok, "expected %s, got %v", reason, err)
		require.Equal(t, map[string]string{"reason": reason}, appErr.Details)
	}
	ids, review, err := lookup.HybridSearchScope(ctx, libraries, nil)
	assertError(err, "retrieval_scope_too_large")
	require.Nil(t, ids)
	require.Nil(t, review)
	_, _, err = lookup.HybridSearchScope(ctx, libraries, make([]string, maxRetrievalDocuments+1))
	assertError(err, "retrieval_scope_too_large")
	ids, _, err = lookup.HybridSearchScope(ctx, libraries, []string{"doc-1"})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{base.ID: {"doc-1"}}, ids)

	unscoped, review, err := lookup.HybridSearchScope(t.Context(), libraries, nil)
	require.NoError(t, err)
	require.Nil(t, unscoped)
	require.Nil(t, review)
	native.err = errors.New("native share unavailable")
	employee := fixture.user("staff", false)
	_, _, err = lookup.HybridSearchScope(retrievalWebContext(t, employee, owner.TenantID), libraries, nil)
	assertError(err, "retrieval_scope_unavailable")
}
