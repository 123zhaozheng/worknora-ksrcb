package bankspace

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func newToolFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	require.NoError(t, f.db.AutoMigrate(&types.Chunk{}))
	return f
}

func setToolIndexingStrategy(t *testing.T, f *fixture, kbID string, strategy types.IndexingStrategy) {
	t.Helper()
	payload, err := json.Marshal(strategy)
	require.NoError(t, err)
	require.NoError(t, f.db.Exec("UPDATE knowledge_bases SET indexing_strategy=? WHERE id=?", string(payload), kbID).Error)
}

func setToolRetrieverEngines(t *testing.T, f *fixture, tenantID uint64, engines ...types.RetrieverEngineParams) {
	t.Helper()
	config := types.RetrieverEngines{Engines: engines}
	require.NoError(t, f.db.Exec("UPDATE tenants SET retriever_engines=? WHERE id=?", config, tenantID).Error)
}

func setToolScopedEngines(t *testing.T, f *fixture, tenantID uint64, engine types.RetrieverEngineType) {
	t.Helper()
	setToolRetrieverEngines(t, f, tenantID,
		types.RetrieverEngineParams{RetrieverType: types.VectorRetrieverType, RetrieverEngineType: engine},
		types.RetrieverEngineParams{RetrieverType: types.KeywordsRetrieverType, RetrieverEngineType: engine},
	)
}

func addToolDocument(t *testing.T, f *fixture, kbID string, tenantID uint64, chunkTypes ...string) (string, []string) {
	t.Helper()
	document := &types.Knowledge{
		KnowledgeBaseID: kbID, TenantID: tenantID, Title: "业务材料", Type: "file",
		ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: 1},
	}
	require.NoError(t, f.db.Create(document).Error)
	chunkIDs := make([]string, 0, len(chunkTypes))
	for index, chunkType := range chunkTypes {
		chunk := types.Chunk{
			ID: uuid.NewString(), TenantID: tenantID, KnowledgeBaseID: kbID, KnowledgeID: document.ID,
			ChunkType: chunkType, Content: "办理业务须核验原始材料。", IsEnabled: true, IndexStatus: "ready",
			ContentRevision: 1, ChunkIndex: index,
		}
		require.NoError(t, types.AssignChunkSeqIDs(f.db, []*types.Chunk{&chunk}))
		require.NoError(t, f.db.Create(&chunk).Error)
		chunkIDs = append(chunkIDs, chunk.ID)
	}
	return document.ID, chunkIDs
}

func addPendingToolDocument(t *testing.T, f *fixture, kbID string, tenantID uint64) string {
	t.Helper()
	document := &types.Knowledge{
		KnowledgeBaseID: kbID, TenantID: tenantID, Title: "解析中的材料", Type: "file",
		ParseStatus: types.ParseStatusProcessing, EnableStatus: "enabled",
	}
	require.NoError(t, f.db.Create(document).Error)
	return document.ID
}

func findToolLibrary(t *testing.T, libraries []ToolLibrary, kbID string) ToolLibrary {
	t.Helper()
	for _, library := range libraries {
		if library.Library.ID == kbID {
			return library
		}
	}
	require.FailNow(t, "knowledge base not found in tool scope", kbID)
	return ToolLibrary{}
}

func TestWebToolCapabilitiesProjection(t *testing.T) {
	f := newToolFixture(t)
	owner, reader, searchOnly := f.user("owner", false), f.user("reader", false), f.user("search", false)
	department := f.dept("运营部", reader)
	kbID := f.kb(owner, "研发资料")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	f.grant(kbID, owner, SubjectUser, reader.UserID, LevelRead, false, false)
	f.grant(kbID, owner, SubjectDepartment, department, LevelRead, false, false)
	f.grant(kbID, owner, SubjectPlaza, plazaSubjectID, LevelSearchOnly, false, false)
	f.grant(kbID, owner, SubjectUser, searchOnly.UserID, LevelSearchOnly, false, false)
	setToolScopedEngines(t, f, owner.TenantID, types.PostgresRetrieverEngineType)
	addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	require.NoError(t, f.db.Create(&Governance{
		KBID: kbID, TenantID: owner.TenantID, Revision: 1, Classification: true,
		Output: true, RestrictPrint: true, Watermark: true,
	}).Error)

	readerScope, err := f.svc.NewWebToolScope(retrievalWebContext(t, reader, reader.TenantID), reader, "all")
	require.NoError(t, err)
	libraries, err := readerScope.Libraries(retrievalWebContext(t, reader, reader.TenantID))
	require.NoError(t, err)
	require.Len(t, libraries, 1)
	library := findToolLibrary(t, libraries, kbID)
	require.Equal(t, []string{"personal", "department", "plaza"}, library.Capability.Spaces)
	require.Equal(t, []string{ToolModeHybrid, ToolModeSemantic, ToolModeKeyword, ToolModeLiteral}, library.Capability.AvailableModes)
	require.Equal(t, ToolModeHybrid, library.Capability.DefaultMode)
	require.Equal(t, []string{ToolActionListDocuments, ToolActionSearchKnowledge, ToolActionReadDocument}, library.Capability.AllowedActions)
	require.Equal(t, ToolReadScopeContext, library.Capability.ReadScope)
	require.NotNil(t, library.Capability.DocumentCount)
	require.Equal(t, int64(1), *library.Capability.DocumentCount)
	require.Equal(t, "controlled", library.Capability.Classification)
	require.Equal(t, ToolAvailabilityReady, library.Capability.Availability)
	require.NotNil(t, library.Capability.IndexingStrategy)
	require.True(t, *library.Capability.IndexingStrategy.Vector)
	require.True(t, *library.Capability.IndexingStrategy.Keyword)
	require.NotNil(t, library.Capability.WikiEnabled)
	require.False(t, *library.Capability.WikiEnabled)
	require.NotNil(t, library.Capability.GraphEnabled)
	require.False(t, *library.Capability.GraphEnabled)
	require.True(t, library.Capability.OutputPolicy.WatermarkEnabled())
	require.True(t, library.Capability.OutputPolicy.PrintRestrictedEnabled())
	require.NotNil(t, library.Capability.OutputPolicy.OriginalDelivery)
	require.False(t, library.Capability.OutputPolicy.OriginalDeliveryEnabled())
	require.True(t, library.Grant.AllowRerank)

	searchContext := retrievalWebContext(t, searchOnly, searchOnly.TenantID)
	searchScope, err := f.svc.NewWebToolScope(searchContext, searchOnly, "all")
	require.NoError(t, err)
	searchLibraries, err := searchScope.Libraries(searchContext)
	require.NoError(t, err)
	limited := findToolLibrary(t, searchLibraries, kbID)
	require.Equal(t, []string{ToolActionListDocuments, ToolActionSearchKnowledge}, limited.Capability.AllowedActions)
	require.Equal(t, ToolReadScopeExcerpt, limited.Capability.ReadScope)
	require.True(t, limited.Capability.OutputPolicy.ExcerptOnlyEnabled())
	require.Nil(t, limited.Capability.IndexingStrategy)
	require.Nil(t, limited.Capability.DocumentCount)
	require.Empty(t, limited.Capability.Classification)
	require.False(t, limited.Grant.AllowRerank)
}

func TestWebToolCapabilitiesEmptyFAQAndPending(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	emptyID := f.kb(owner, "空资料库")
	pendingID := f.kb(owner, "解析中资料库")
	faqID := f.kb(owner, "常见问答")
	setToolIndexingStrategy(t, f, emptyID, types.DefaultIndexingStrategy())
	setToolIndexingStrategy(t, f, pendingID, types.DefaultIndexingStrategy())
	require.NoError(t, f.db.Model(&types.KnowledgeBase{}).Where("id=?", faqID).Update("type", types.KnowledgeBaseTypeFAQ).Error)
	addPendingToolDocument(t, f, pendingID, owner.TenantID)
	f.kb(owner, "xxxx")

	ctx := retrievalWebContext(t, owner, owner.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	require.Len(t, libraries, 3)

	empty := findToolLibrary(t, libraries, emptyID)
	require.Equal(t, ToolAvailabilityEmpty, empty.Capability.Availability)
	require.Equal(t, []string{ToolActionListDocuments}, empty.Capability.AllowedActions)
	require.Empty(t, empty.Capability.AvailableModes)
	require.NotNil(t, empty.Capability.DocumentCount)
	require.Zero(t, *empty.Capability.DocumentCount)
	require.Equal(t, ToolReadScopeNone, empty.Capability.ReadScope)

	pending := findToolLibrary(t, libraries, pendingID)
	require.Equal(t, ToolAvailabilityPending, pending.Capability.Availability)
	require.Empty(t, pending.Capability.AvailableModes)
	require.NotNil(t, pending.Capability.DocumentCount)
	require.Zero(t, *pending.Capability.DocumentCount)

	faq := findToolLibrary(t, libraries, faqID)
	require.Equal(t, ToolAvailabilityUnsupported, faq.Capability.Availability)
	require.Empty(t, faq.Capability.AllowedActions)
	require.Empty(t, faq.Capability.AvailableModes)
	require.Nil(t, faq.Capability.DocumentCount)
	require.Equal(t, ToolReadScopeNone, faq.Capability.ReadScope)
}

func TestToolModesRespectPolicyEngineEmbeddingAndSummaryChunks(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "制度库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	ctx := retrievalWebContext(t, owner, owner.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)

	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET mode=?, rerank=? WHERE id=1", ToolModeKeyword, true).Error)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	library := findToolLibrary(t, libraries, kbID)
	require.Equal(t, []string{ToolModeKeyword, ToolModeLiteral}, library.Capability.AvailableModes)
	require.True(t, library.Grant.AllowRerank)

	setToolRetrieverEngines(t, f, owner.TenantID,
		types.RetrieverEngineParams{RetrieverType: types.KeywordsRetrieverType, RetrieverEngineType: types.SQLiteRetrieverEngineType})
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET mode=?, rerank=? WHERE id=1", "vector", false).Error)
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	library = findToolLibrary(t, libraries, kbID)
	require.Equal(t, []string{ToolModeLiteral}, library.Capability.AvailableModes)
	require.False(t, library.Grant.AllowRerank)

	setToolScopedEngines(t, f, owner.TenantID, types.QdrantRetrieverEngineType)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET mode=?, rerank=? WHERE id=1", ToolModeHybrid, true).Error)
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	library = findToolLibrary(t, libraries, kbID)
	require.Equal(t, []string{ToolModeLiteral}, library.Capability.AvailableModes)

	summaryKB := f.kb(owner, "摘要库")
	setToolIndexingStrategy(t, f, summaryKB, types.DefaultIndexingStrategy())
	addToolDocument(t, f, summaryKB, owner.TenantID, types.ChunkTypeSummary)
	setToolScopedEngines(t, f, owner.TenantID, types.PostgresRetrieverEngineType)
	scope, err = f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	summary := findToolLibrary(t, libraries, summaryKB)
	require.Equal(t, ToolAvailabilityPending, summary.Capability.Availability)
	require.NotNil(t, summary.Capability.DocumentCount)
	require.Zero(t, *summary.Capability.DocumentCount)
	require.Empty(t, summary.Capability.AvailableModes)

	embeddingKB := f.kb(owner, "向量库")
	setToolIndexingStrategy(t, f, embeddingKB, types.DefaultIndexingStrategy())
	require.NoError(t, f.db.Model(&types.KnowledgeBase{}).Where("id=?", embeddingKB).Update("embedding_model_id", "embed-1").Error)
	addToolDocument(t, f, embeddingKB, owner.TenantID, types.ChunkTypeText)
	scope, err = f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	f.svc.models = &toolModelStub{model: &types.Model{
		ID: "embed-1", TenantID: owner.TenantID, Type: types.ModelTypeEmbedding, Status: types.ModelStatusDownloading,
	}}
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	library = findToolLibrary(t, libraries, embeddingKB)
	require.Equal(t, []string{ToolModeKeyword, ToolModeLiteral}, library.Capability.AvailableModes)
	f.svc.models.(*toolModelStub).model.Status = types.ModelStatusActive
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	library = findToolLibrary(t, libraries, embeddingKB)
	require.Equal(t, []string{ToolModeHybrid, ToolModeSemantic, ToolModeKeyword, ToolModeLiteral}, library.Capability.AvailableModes)
}

type toolModelStub struct {
	interfaces.ModelService
	model *types.Model
}

func (stub *toolModelStub) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	if stub.model != nil && stub.model.ID == id {
		copyModel := *stub.model
		return &copyModel, nil
	}
	return nil, nil
}

type toolKBServiceStub struct {
	interfaces.KnowledgeBaseService
	calls       int
	knowledge   map[string]*types.KnowledgeBase
	wrongTenant uint64
}

func (stub *toolKBServiceStub) GetKnowledgeBasesByIDsOnly(_ context.Context, ids []string) ([]*types.KnowledgeBase, error) {
	stub.calls++
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if source := stub.knowledge[id]; source != nil {
			copyBase := *source
			if stub.wrongTenant != 0 {
				copyBase.TenantID = stub.wrongTenant
			}
			out = append(out, &copyBase)
		}
	}
	return out, nil
}

func TestToolScopePrefersPublicKnowledgeBaseLookup(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "公开服务库")
	setToolIndexingStrategy(t, f, kbID, types.DefaultIndexingStrategy())
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	addToolDocument(t, f, kbID, owner.TenantID, types.ChunkTypeText)
	stub := &toolKBServiceStub{knowledge: map[string]*types.KnowledgeBase{
		kbID: {
			ID: kbID, Name: "公开服务库", Type: types.KnowledgeBaseTypeDocument, TenantID: owner.TenantID,
			IndexingStrategy: types.DefaultIndexingStrategy(),
		},
	}}
	f.svc.search = &searchServices{libraries: stub}
	ctx := retrievalWebContext(t, owner, owner.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, libraries)
	require.Greater(t, stub.calls, 0)

	stub.wrongTenant = owner.TenantID + 999
	libraries, err = scope.Libraries(ctx)
	require.NoError(t, err)
	require.Empty(t, libraries)
}

func TestToolIndexingStrategyNullDefaultsAndAllOffRespected(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("owner", false)
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	nullKB := f.kb(owner, "默认策略库")
	addToolDocument(t, f, nullKB, owner.TenantID, types.ChunkTypeText)
	offKB := f.kb(owner, "全关闭策略库")
	setToolIndexingStrategy(t, f, offKB, types.IndexingStrategy{})
	addToolDocument(t, f, offKB, owner.TenantID, types.ChunkTypeText)

	ctx := retrievalWebContext(t, owner, owner.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, owner, "all")
	require.NoError(t, err)
	libraries, err := scope.Libraries(ctx)
	require.NoError(t, err)
	require.Equal(t,
		[]string{ToolModeHybrid, ToolModeSemantic, ToolModeKeyword, ToolModeLiteral},
		findToolLibrary(t, libraries, nullKB).Capability.AvailableModes,
	)
	require.Equal(t, []string{ToolModeLiteral}, findToolLibrary(t, libraries, offKB).Capability.AvailableModes)
}
