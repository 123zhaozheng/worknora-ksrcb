package bankspace

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type toolSearchTestPublicCall struct {
	ctx     context.Context
	primary string
	params  types.SearchParams
}

type toolSearchTestKBService struct {
	interfaces.KnowledgeBaseService
	knowledge    map[string]*types.KnowledgeBase
	hybridCalls  []toolSearchTestPublicCall
	rerankCalls  []toolSearchTestPublicCall
	hybridFn     func(context.Context, string, types.SearchParams) ([]*types.SearchResult, error)
	withRerankFn func(context.Context, string, types.SearchParams) (*types.RetrievalResult, error)
}

func (s *toolSearchTestKBService) GetKnowledgeBasesByIDsOnly(
	_ context.Context,
	ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if source := s.knowledge[id]; source != nil {
			copyBase := *source
			out = append(out, &copyBase)
		}
	}
	return out, nil
}

func (s *toolSearchTestKBService) ResolveEmbeddingModelKeys(
	_ context.Context,
	kbs []*types.KnowledgeBase,
) map[string]string {
	out := make(map[string]string, len(kbs))
	for _, kb := range kbs {
		if kb == nil {
			continue
		}
		if kb.EmbeddingModelID != "" {
			out[kb.ID] = "embedding:" + kb.EmbeddingModelID
		} else {
			out[kb.ID] = "embedding:none:" + kb.ID
		}
	}
	return out
}

func (s *toolSearchTestKBService) HybridSearch(
	ctx context.Context,
	id string,
	params types.SearchParams,
) ([]*types.SearchResult, error) {
	s.hybridCalls = append(s.hybridCalls, toolSearchTestPublicCall{
		ctx: ctx, primary: id, params: params,
	})
	if s.hybridFn != nil {
		return s.hybridFn(ctx, id, params)
	}
	return nil, nil
}

func (s *toolSearchTestKBService) HybridSearchWithRerank(
	ctx context.Context,
	id string,
	params types.SearchParams,
) (*types.RetrievalResult, error) {
	s.rerankCalls = append(s.rerankCalls, toolSearchTestPublicCall{
		ctx: ctx, primary: id, params: params,
	})
	if s.withRerankFn != nil {
		return s.withRerankFn(ctx, id, params)
	}
	return &types.RetrievalResult{}, nil
}

type toolSearchTestDocumentService struct {
	interfaces.KnowledgeService
	docs        []*types.Knowledge
	scopes      []types.KnowledgeSearchScope
	afterSearch func()
}

func (s *toolSearchTestDocumentService) SearchKnowledgeForScopes(
	_ context.Context,
	scopes []types.KnowledgeSearchScope,
	keyword string,
	offset, limit int,
	fileTypes []string,
) ([]*types.Knowledge, bool, int64, error) {
	s.scopes = append(s.scopes, scopes...)
	filtered := make([]*types.Knowledge, 0, len(s.docs))
	for _, doc := range s.docs {
		if doc == nil {
			continue
		}
		for _, scope := range scopes {
			if scope.KBID == doc.KnowledgeBaseID && scope.TenantID == doc.TenantID {
				filtered = append(filtered, doc)
				break
			}
		}
	}
	total := int64(len(filtered))
	if s.afterSearch != nil {
		s.afterSearch()
	}
	if offset >= len(filtered) {
		return []*types.Knowledge{}, false, total, nil
	}
	end := min(len(filtered), offset+limit)
	return append([]*types.Knowledge(nil), filtered[offset:end]...), end < len(filtered), total, nil
}

type toolSearchTestChunkService struct {
	interfaces.ChunkService
	chunks map[string]*types.Chunk
}

func (s *toolSearchTestChunkService) GetChunkByID(_ context.Context, id string) (*types.Chunk, error) {
	chunk := s.chunks[id]
	if chunk == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return chunk, nil
}

type toolSearchTestModelService struct {
	interfaces.ModelService
	models map[string]*types.Model
}

func (s *toolSearchTestModelService) ListModels(context.Context) ([]*types.Model, error) {
	var all []*types.Model
	for _, model := range s.models {
		all = append(all, model)
	}
	return all, nil
}

func (s *toolSearchTestModelService) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	model := s.models[id]
	if model == nil {
		return nil, nil
	}
	copyModel := *model
	return &copyModel, nil
}

type toolSearchTestEnvironment struct {
	f               *fixture
	actor           Actor
	ctx             context.Context
	scope           *ToolScope
	session         *ToolSession
	kbService       *toolSearchTestKBService
	documentService *toolSearchTestDocumentService
	chunkService    *toolSearchTestChunkService
}

func toolSearchTestSetEngines(t *testing.T, f *fixture, tenantID uint64) {
	t.Helper()
	config := types.RetrieverEngines{Engines: []types.RetrieverEngineParams{
		{RetrieverType: types.VectorRetrieverType, RetrieverEngineType: types.SQLiteRetrieverEngineType},
		{RetrieverType: types.KeywordsRetrieverType, RetrieverEngineType: types.SQLiteRetrieverEngineType},
	}}
	require.NoError(t, f.db.Exec("UPDATE tenants SET retriever_engines=? WHERE id=?", config, tenantID).Error)
}

func toolSearchTestPublicKB(
	kbID, name string,
	tenantID uint64,
	embeddingModelID string,
) *types.KnowledgeBase {
	return &types.KnowledgeBase{
		ID:               kbID,
		Name:             name,
		Type:             types.KnowledgeBaseTypeDocument,
		TenantID:         tenantID,
		EmbeddingModelID: embeddingModelID,
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true, KeywordEnabled: true},
	}
}

func toolSearchTestSeedDocument(
	t *testing.T,
	f *fixture,
	kbID string,
	owner Actor,
	title string,
	contents ...string,
) (string, []*types.Chunk) {
	t.Helper()
	require.NoError(t, f.db.AutoMigrate(&types.Chunk{}))
	document := &types.Knowledge{
		ID:              uuid.NewString(),
		TenantID:        owner.TenantID,
		KnowledgeBaseID: kbID,
		Title:           title,
		FileName:        title + ".txt",
		Type:            "file",
		ParseStatus:     types.ParseStatusCompleted,
		EnableStatus:    "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: 1},
	}
	require.NoError(t, f.db.Create(document).Error)
	var maxSeq int64
	require.NoError(t, f.db.Model(&types.Chunk{}).Select("COALESCE(MAX(seq_id),0)").Scan(&maxSeq).Error)
	chunks := make([]*types.Chunk, 0, len(contents))
	offset := 0
	for index, content := range contents {
		maxSeq++
		length := utf8.RuneCountInString(content)
		chunk := &types.Chunk{
			ID:              uuid.NewString(),
			SeqID:           maxSeq,
			TenantID:        owner.TenantID,
			KnowledgeID:     document.ID,
			KnowledgeBaseID: kbID,
			Content:         content,
			ContentRevision: 1,
			IndexStatus:     "ready",
			ChunkIndex:      index,
			IsEnabled:       true,
			Status:          int(types.ChunkStatusIndexed),
			StartAt:         offset,
			EndAt:           offset + length,
			ChunkType:       types.ChunkTypeText,
		}
		require.NoError(t, f.db.Create(chunk).Error)
		chunks = append(chunks, chunk)
		offset += length
	}
	return document.ID, chunks
}

func toolSearchTestNewEnvironment(
	t *testing.T,
	f *fixture,
	actor Actor,
	publicKBs map[string]*types.KnowledgeBase,
	docs []*types.Knowledge,
	chunks []*types.Chunk,
) *toolSearchTestEnvironment {
	t.Helper()
	kbService := &toolSearchTestKBService{knowledge: publicKBs}
	documentService := &toolSearchTestDocumentService{docs: docs}
	chunkMap := make(map[string]*types.Chunk, len(chunks))
	for _, chunk := range chunks {
		if chunk != nil {
			chunkMap[chunk.ID] = chunk
		}
	}
	chunkService := &toolSearchTestChunkService{chunks: chunkMap}
	f.svc.search = &searchServices{libraries: kbService, documents: documentService}
	ctx := retrievalWebContext(t, actor, actor.TenantID)
	scope, err := f.svc.NewWebToolScope(ctx, actor, "all")
	require.NoError(t, err)
	_, err = scope.Libraries(ctx)
	require.NoError(t, err)
	ctx = types.WithReaderVisibility(context.WithValue(ctx, toolActionKey{}, ToolActionSearchKnowledge))
	return &toolSearchTestEnvironment{
		f:               f,
		actor:           actor,
		ctx:             ctx,
		scope:           scope,
		session:         NewToolSession(scope, chunkService),
		kbService:       kbService,
		documentService: documentService,
		chunkService:    chunkService,
	}
}

func toolSearchTestNewConnectorEnvironment(
	t *testing.T,
	f *fixture,
	actor Actor,
	grants *[]ToolGrant,
	publicKBs map[string]*types.KnowledgeBase,
	docs []*types.Knowledge,
	chunks []*types.Chunk,
) *toolSearchTestEnvironment {
	t.Helper()
	kbService := &toolSearchTestKBService{knowledge: publicKBs}
	documentService := &toolSearchTestDocumentService{docs: docs}
	chunkMap := make(map[string]*types.Chunk, len(chunks))
	for _, chunk := range chunks {
		if chunk != nil {
			chunkMap[chunk.ID] = chunk
		}
	}
	chunkService := &toolSearchTestChunkService{chunks: chunkMap}
	f.svc.search = &searchServices{libraries: kbService, documents: documentService}
	addToolTenantMember(t, f, actor)
	connectionID := uuid.NewString()
	ctx := connectorToolContext(t, actor, connectionID)
	scope, err := f.svc.NewConnectorToolScope(ctx, actor, connectionID, func(context.Context) ([]ToolGrant, error) {
		out := make([]ToolGrant, 0, len(*grants))
		for _, grant := range *grants {
			out = append(out, cloneToolGrant(grant))
		}
		return out, nil
	})
	require.NoError(t, err)
	scopedCtx, err := scope.WithContext(ctx)
	require.NoError(t, err)
	scopedCtx = types.WithReaderVisibility(context.WithValue(scopedCtx, toolActionKey{}, ToolActionSearchKnowledge))
	return &toolSearchTestEnvironment{
		f:               f,
		actor:           actor,
		ctx:             scopedCtx,
		scope:           scope,
		session:         NewToolSession(scope, chunkService),
		kbService:       kbService,
		documentService: documentService,
		chunkService:    chunkService,
	}
}

func toolSearchTestResultHit(
	kbID, documentID string,
	chunk *types.Chunk,
	score float64,
	metadata map[string]string,
) *types.SearchResult {
	return &types.SearchResult{
		ID:              chunk.ID,
		KnowledgeID:     documentID,
		KnowledgeBaseID: kbID,
		Content:         chunk.Content,
		ContentRevision: chunk.ContentRevision,
		ChunkIndex:      chunk.ChunkIndex,
		ChunkType:       chunk.ChunkType,
		Score:           score,
		Metadata:        metadata,
		MatchType:       types.MatchTypeKeywords,
	}
}

func toolSearchTestItem(t *testing.T, result ToolResult, index int) map[string]any {
	t.Helper()
	require.Greater(t, len(result.Items), index)
	item, ok := result.Items[index].(map[string]any)
	require.True(t, ok)
	return item
}

func TestToolSearchLiteralEscapesWildcardsAndPagesSnapshot(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "制度库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", false).Error)

	docOne, chunksOne := toolSearchTestSeedDocument(t, f, kbID, owner, "优惠规则",
		"优惠 100% 办理规则", "优惠 100X 办理规则", "编号 A_B 申请", "编号 AXB 申请")
	docTwo, chunksTwo := toolSearchTestSeedDocument(t, f, kbID, owner, "补充规则",
		"再次出现 100% 条款")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id IN ?", []string{docOne, docTwo}).Find(&docs).Error)
	allChunks := append(append([]*types.Chunk{}, chunksOne...), chunksTwo...)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "制度库", owner.TenantID, ""),
	}, docs, allChunks)

	args := searchArguments{Query: "100%", Mode: ToolModeLiteral, Limit: 1}
	first := env.session.searchKnowledge(env.ctx, args)
	require.Equal(t, "ok", first.Status)
	require.Len(t, first.Items, 1)
	require.True(t, first.HasMore)
	require.NotEmpty(t, first.NextCursor)
	require.Empty(t, env.kbService.hybridCalls)
	require.Empty(t, env.kbService.rerankCalls)
	firstItem := toolSearchTestItem(t, first, 0)
	require.Contains(t, firstItem["text"], "100%")
	require.NotContains(t, firstItem["text"], "100X")
	require.Equal(t, 1, firstItem["rank"])
	require.NotEmpty(t, firstItem["evidence_id"])
	require.NotEmpty(t, firstItem["document_id"])
	require.NotEmpty(t, firstItem["chunk_id"])
	require.Equal(t, true, firstItem["can_read_context"])
	require.Len(t, first.Modes, 1)
	require.Equal(t, ToolModeLiteral, first.Modes[0].ModeUsed)
	require.Equal(t, toolSearchRerankDisabled, first.Modes[0].Rerank)
	libraryHandle, err := env.scope.ResolveHandle(env.ctx, first.Modes[0].KBID)
	require.NoError(t, err)
	require.Equal(t, ToolHandleLibrary, libraryHandle.Kind)
	require.Equal(t, kbID, libraryHandle.KBID)
	require.NotEmpty(t, first.Diagnostics)
	foundGroupRank := false
	foundSelected := false
	for _, diagnostic := range first.Diagnostics {
		if diagnostic.Reason == toolSearchReasonGroupCandidate {
			if diagnostic.Rank == 1 && diagnostic.Score == nil && diagnostic.RerankScore == nil {
				foundGroupRank = true
			}
		}
		if diagnostic.Reason == toolSearchReasonSelected {
			foundSelected = diagnostic.Rank == 1 && diagnostic.Score == nil && diagnostic.RerankScore == nil
		}
	}
	require.True(t, foundGroupRank)
	require.True(t, foundSelected)

	var cursor toolSearchCursorState
	require.NoError(t, env.session.decodeCursor(env.ctx, first.NextCursor, &cursor))
	require.Equal(t, toolSearchCursorKind, cursor.Kind)
	require.Equal(t, toolSearchCursorVersion, cursor.Version)
	require.Equal(t, "100%", cursor.Query)
	require.Equal(t, []string{kbID}, cursor.Targets)

	secondArgs := args
	secondArgs.Cursor = first.NextCursor
	second := env.session.searchKnowledge(env.ctx, secondArgs)
	require.Equal(t, "ok", second.Status)
	require.Len(t, second.Items, 1)
	require.False(t, second.HasMore)
	require.Empty(t, second.NextCursor)
	secondItem := toolSearchTestItem(t, second, 0)
	require.Contains(t, secondItem["text"], "100%")
	require.Equal(t, 2, secondItem["rank"])
	require.Empty(t, env.kbService.hybridCalls)

	underscore := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "A_B", Mode: ToolModeLiteral,
	})
	require.Equal(t, "ok", underscore.Status)
	require.Len(t, underscore.Items, 1)
	underscoreItem := toolSearchTestItem(t, underscore, 0)
	require.Contains(t, underscoreItem["text"], "A_B")
	require.NotContains(t, underscoreItem["text"], "AXB")
}

func TestToolSearchHybridGroupsRerankAndAuditsCandidates(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbA, kbB := f.kb(owner, "甲库"), f.kb(owner, "乙库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=?,recall=20,top_k=7 WHERE id=1", true).Error)
	require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET rerank_id=? WHERE id=1", "rerank-1").Error)
	f.svc.models = &toolSearchTestModelService{models: map[string]*types.Model{
		"embed-a":  {ID: "embed-a", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsBuiltin: true},
		"embed-b":  {ID: "embed-b", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsBuiltin: true},
		"rerank-1": {ID: "rerank-1", Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsBuiltin: true},
	}}

	docA, chunksA := toolSearchTestSeedDocument(t, f, kbA, owner, "甲材料",
		"甲库首条政策", "甲库次条政策")
	docB, chunksB := toolSearchTestSeedDocument(t, f, kbB, owner, "乙材料",
		"乙库首条政策", "乙库次条政策")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id IN ?", []string{docA, docB}).Find(&docs).Error)
	chunks := append(append([]*types.Chunk{}, chunksA...), chunksB...)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbA: toolSearchTestPublicKB(kbA, "甲库", owner.TenantID, "embed-a"),
		kbB: toolSearchTestPublicKB(kbB, "乙库", owner.TenantID, "embed-b"),
	}, docs, chunks)

	env.kbService.withRerankFn = func(
		ctx context.Context,
		primary string,
		params types.SearchParams,
	) (*types.RetrievalResult, error) {
		require.True(t, types.ReaderVisibility(ctx))
		require.True(t, params.SkipContextEnrichment)
		require.Equal(t, 20, params.MatchCount)
		require.False(t, params.DisableVectorMatch)
		require.False(t, params.DisableKeywordsMatch)
		require.NotNil(t, params.Rerank)
		require.True(t, params.Rerank.IsEnabled())
		require.Equal(t, "rerank-1", params.Rerank.ModelID)
		require.Equal(t, 7, params.Rerank.TopK)
		require.Equal(t, []string{primary}, params.KnowledgeBaseIDs)

		var results []*types.SearchResult
		switch primary {
		case kbA:
			require.Equal(t, []string{docA}, params.KnowledgeIDs)
			results = []*types.SearchResult{
				toolSearchTestResultHit(kbA, docA, chunksA[0], 0.82, map[string]string{
					"base_score": "0.8000", "model_score": "0.9000",
				}),
				toolSearchTestResultHit(kbA, docA, chunksA[1], 0.66, map[string]string{
					"base_score": "0.7000", "model_score": "0.5000",
				}),
			}
		case kbB:
			require.Equal(t, []string{docB}, params.KnowledgeIDs)
			results = []*types.SearchResult{
				toolSearchTestResultHit(kbB, docB, chunksB[0], 0.84, map[string]string{
					"base_score": "0.4000", "model_score": "0.9500",
				}),
				toolSearchTestResultHit(kbB, docB, chunksB[1], 0.25, map[string]string{
					"base_score": "0.3000", "model_score": "0.2000",
				}),
			}
		default:
			require.Fail(t, "unexpected primary knowledge base", primary)
		}
		return &types.RetrievalResult{
			Results: results,
			Meta: types.RetrievalMeta{Rerank: &types.RerankDiagnostics{
				Applied: true, Outcome: types.RerankOutcomeOK,
				CandidateCount: len(results), ResultCount: len(results),
			}},
		}, nil
	}

	result := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "政策", Limit: 2,
	})
	require.Equal(t, "ok", result.Status)
	require.Len(t, result.Items, 2)
	require.True(t, result.HasMore)
	require.NotEmpty(t, result.NextCursor)
	require.Len(t, env.kbService.rerankCalls, 2)
	require.Empty(t, env.kbService.hybridCalls)

	firstKB := kbA
	if kbB < kbA {
		firstKB = kbB
	}
	firstItem := toolSearchTestItem(t, result, 0)
	secondItem := toolSearchTestItem(t, result, 1)
	if firstKB == kbA {
		require.Contains(t, firstItem["text"], "甲库首条")
		require.Contains(t, secondItem["text"], "乙库首条")
	} else {
		require.Contains(t, firstItem["text"], "乙库首条")
		require.Contains(t, secondItem["text"], "甲库首条")
	}
	require.Equal(t, 1, firstItem["rank"])
	require.Equal(t, 2, secondItem["rank"])
	require.Equal(t, true, firstItem["can_read_context"])

	require.Len(t, result.Modes, 2)
	modeByLibrary := make(map[string]ToolModeResult)
	for _, mode := range result.Modes {
		handle, err := env.scope.ResolveHandle(env.ctx, mode.KBID)
		require.NoError(t, err)
		require.Equal(t, ToolHandleLibrary, handle.Kind)
		modeByLibrary[handle.KBID] = mode
	}
	for _, kbID := range []string{kbA, kbB} {
		mode := modeByLibrary[kbID]
		require.Equal(t, ToolModeHybrid, mode.ModeUsed)
		require.Equal(t, toolSearchRerankApplied, mode.Rerank)
		require.False(t, mode.Degraded)
		require.Empty(t, mode.FallbackReason)
	}

	var selected []ToolDiagnostic
	var groupCandidates []ToolDiagnostic
	var queued []ToolDiagnostic
	for _, diagnostic := range result.Diagnostics {
		switch diagnostic.Reason {
		case toolSearchReasonSelected:
			selected = append(selected, diagnostic)
		case toolSearchReasonGroupCandidate:
			groupCandidates = append(groupCandidates, diagnostic)
		case toolSearchReasonQueued:
			queued = append(queued, diagnostic)
		}
	}
	require.Len(t, selected, 2)
	require.Len(t, groupCandidates, 4)
	require.Len(t, queued, 2)
	groupRankCounts := make(map[int]int)
	for _, diagnostic := range groupCandidates {
		groupRankCounts[diagnostic.Rank]++
		require.NotNil(t, diagnostic.Score)
		require.NotNil(t, diagnostic.RerankScore)
	}
	require.Equal(t, map[int]int{1: 2, 2: 2}, groupRankCounts)
	for _, diagnostic := range selected {
		require.NotNil(t, diagnostic.Score)
		require.NotNil(t, diagnostic.RerankScore)
		if diagnostic.Rank == 1 {
			if firstKB == kbA {
				require.InDelta(t, 0.8, *diagnostic.Score, 1e-9)
				require.InDelta(t, 0.9, *diagnostic.RerankScore, 1e-9)
			} else {
				require.InDelta(t, 0.4, *diagnostic.Score, 1e-9)
				require.InDelta(t, 0.95, *diagnostic.RerankScore, 1e-9)
			}
		}
	}

	continuedArgs := searchArguments{Query: "政策", Limit: 2, Cursor: result.NextCursor}
	continued := env.session.searchKnowledge(env.ctx, continuedArgs)
	require.Equal(t, "ok", continued.Status)
	require.Len(t, continued.Items, 2)
	require.False(t, continued.HasMore)
	require.Len(t, env.kbService.rerankCalls, 2)
	require.Empty(t, env.kbService.hybridCalls)
	continuedSelected := 0
	continuedGroupCandidates := 0
	for _, diagnostic := range continued.Diagnostics {
		switch diagnostic.Reason {
		case toolSearchReasonSelected:
			continuedSelected++
		case toolSearchReasonGroupCandidate:
			continuedGroupCandidates++
		}
	}
	require.Equal(t, 2, continuedSelected)
	require.Zero(t, continuedGroupCandidates)
}

func TestToolSearchModeFlagsHybridFallbackAndDefault(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "制度库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", false).Error)
	docID, chunks := toolSearchTestSeedDocument(t, f, kbID, owner, "制度材料", "关键词制度条款")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "制度库", owner.TenantID, ""),
	}, docs, chunks)
	hit := toolSearchTestResultHit(kbID, docID, chunks[0], 0.7, nil)
	env.kbService.hybridFn = func(
		_ context.Context,
		_ string,
		params types.SearchParams,
	) ([]*types.SearchResult, error) {
		if !params.DisableVectorMatch && !params.DisableKeywordsMatch {
			return nil, errors.New("hybrid channel unavailable")
		}
		return []*types.SearchResult{hit}, nil
	}

	keyword := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword,
	})
	require.Equal(t, "ok", keyword.Status)
	require.Len(t, env.kbService.hybridCalls, 1)
	require.True(t, env.kbService.hybridCalls[0].params.DisableVectorMatch)
	require.False(t, env.kbService.hybridCalls[0].params.DisableKeywordsMatch)
	require.Equal(t, ToolModeKeyword, keyword.Modes[0].ModeUsed)

	env.kbService.hybridCalls = nil
	semantic := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeSemantic,
	})
	require.Equal(t, "ok", semantic.Status)
	require.Len(t, env.kbService.hybridCalls, 1)
	require.False(t, env.kbService.hybridCalls[0].params.DisableVectorMatch)
	require.True(t, env.kbService.hybridCalls[0].params.DisableKeywordsMatch)
	require.Equal(t, ToolModeSemantic, semantic.Modes[0].ModeUsed)

	env.kbService.hybridCalls = nil
	fallback := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeHybrid,
	})
	require.Equal(t, "ok", fallback.Status)
	require.Len(t, env.kbService.hybridCalls, 2)
	require.False(t, env.kbService.hybridCalls[0].params.DisableVectorMatch)
	require.False(t, env.kbService.hybridCalls[0].params.DisableKeywordsMatch)
	require.True(t, env.kbService.hybridCalls[1].params.DisableVectorMatch)
	require.False(t, env.kbService.hybridCalls[1].params.DisableKeywordsMatch)
	require.Equal(t, ToolModeKeyword, fallback.Modes[0].ModeUsed)
	require.True(t, fallback.Modes[0].Degraded)
	require.Contains(t, fallback.Modes[0].FallbackReason, "hybrid_channel_unavailable")

	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET mode=? WHERE id=1", ToolModeKeyword).Error)
	beforeCalls := len(env.kbService.hybridCalls)
	unavailable := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeHybrid,
	})
	require.Equal(t, "mode_unavailable", unavailable.Status)
	require.Len(t, env.kbService.hybridCalls, beforeCalls)

	defaulted := env.session.searchKnowledge(env.ctx, searchArguments{Query: "制度"})
	require.Equal(t, "ok", defaulted.Status)
	require.Equal(t, ToolModeKeyword, defaulted.Modes[0].ModeUsed)
	require.False(t, defaulted.Modes[0].Degraded)

	env.kbService.hybridFn = func(
		_ context.Context,
		_ string,
		_ types.SearchParams,
	) ([]*types.SearchResult, error) {
		return nil, errors.New("explicit mode unavailable upstream")
	}
	beforeCalls = len(env.kbService.hybridCalls)
	failedKeyword := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword,
	})
	require.Equal(t, "dependency_unavailable", failedKeyword.Status)
	require.Len(t, env.kbService.hybridCalls, beforeCalls+1)
	require.True(t, env.kbService.hybridCalls[beforeCalls].params.DisableVectorMatch)
	require.False(t, env.kbService.hybridCalls[beforeCalls].params.DisableKeywordsMatch)
	require.Equal(t, ToolModeKeyword, failedKeyword.Modes[0].ModeUsed)

	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET mode=? WHERE id=1", "vector").Error)
	beforeCalls = len(env.kbService.hybridCalls)
	failedSemantic := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeSemantic,
	})
	require.Equal(t, "dependency_unavailable", failedSemantic.Status)
	require.Len(t, env.kbService.hybridCalls, beforeCalls+1)
	require.True(t, env.kbService.hybridCalls[beforeCalls].params.DisableKeywordsMatch)
	require.False(t, env.kbService.hybridCalls[beforeCalls].params.DisableVectorMatch)
	require.Equal(t, ToolModeSemantic, failedSemantic.Modes[0].ModeUsed)
}

func TestToolSearchExplicitEmptyAndDocumentWhitelist(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbA, kbB := f.kb(owner, "甲库"), f.kb(owner, "乙库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", false).Error)
	docA, chunksA := toolSearchTestSeedDocument(t, f, kbA, owner, "甲一", "甲一制度")
	docA2, chunksA2 := toolSearchTestSeedDocument(t, f, kbA, owner, "甲二", "甲二制度")
	docB, chunksB := toolSearchTestSeedDocument(t, f, kbB, owner, "乙一", "乙一制度")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id IN ?", []string{docA, docA2, docB}).Find(&docs).Error)
	chunks := append(append(append([]*types.Chunk{}, chunksA...), chunksA2...), chunksB...)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbA: toolSearchTestPublicKB(kbA, "甲库", owner.TenantID, ""),
		kbB: toolSearchTestPublicKB(kbB, "乙库", owner.TenantID, ""),
	}, docs, chunks)

	emptySet := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword, KBIDs: []string{},
	})
	require.Equal(t, "empty", emptySet.Status)
	require.Empty(t, emptySet.Items)
	require.Empty(t, env.kbService.hybridCalls)

	emptyDocuments := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword, DocumentIDs: []string{},
	})
	require.Equal(t, "empty", emptyDocuments.Status)
	require.Empty(t, env.kbService.hybridCalls)

	libraryAHandle, err := env.scope.IssueHandle(env.ctx, ToolHandleSpec{
		Kind: ToolHandleLibrary, KBID: kbA,
	}, 0)
	require.NoError(t, err)
	documentAHandle, err := env.scope.IssueHandle(env.ctx, ToolHandleSpec{
		Kind: ToolHandleDocument, KBID: kbA, DocumentID: docA, DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)
	documentBHandle, err := env.scope.IssueHandle(env.ctx, ToolHandleSpec{
		Kind: ToolHandleDocument, KBID: kbB, DocumentID: docB, DocumentRevision: 1,
	}, 0)
	require.NoError(t, err)

	env.kbService.hybridFn = func(
		_ context.Context,
		_ string,
		params types.SearchParams,
	) ([]*types.SearchResult, error) {
		require.Equal(t, []string{docA}, params.KnowledgeIDs)
		return []*types.SearchResult{
			toolSearchTestResultHit(kbA, docA, chunksA[0], 0.9, nil),
		}, nil
	}
	filtered := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword, DocumentIDs: []string{documentAHandle.Token},
	})
	require.Equal(t, "ok", filtered.Status)
	require.Len(t, filtered.Items, 1)
	require.Len(t, env.kbService.hybridCalls, 1)
	require.Equal(t, []string{kbA}, env.kbService.hybridCalls[0].params.KnowledgeBaseIDs)
	require.Equal(t, []string{docA}, env.kbService.hybridCalls[0].params.KnowledgeIDs)
	require.Len(t, filtered.Modes, 1)

	beforeCalls := len(env.kbService.hybridCalls)
	outOfScope := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword,
		KBIDs: []string{libraryAHandle.Token}, DocumentIDs: []string{documentBHandle.Token},
	})
	require.Equal(t, "resource_unavailable", outOfScope.Status)
	require.Len(t, env.kbService.hybridCalls, beforeCalls)

	wrongKind := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeKeyword, KBIDs: []string{documentAHandle.Token},
	})
	require.Equal(t, "resource_unavailable", wrongKind.Status)
	require.Len(t, env.kbService.hybridCalls, beforeCalls)
}

func TestToolSearchCursorSnapshotAndBinding(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "制度库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", false).Error)
	docID, chunks := toolSearchTestSeedDocument(t, f, kbID, owner, "制度材料", "首条制度", "次条制度")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "制度库", owner.TenantID, ""),
	}, docs, chunks)
	env.kbService.hybridFn = func(
		_ context.Context,
		_ string,
		_ types.SearchParams,
	) ([]*types.SearchResult, error) {
		return []*types.SearchResult{
			toolSearchTestResultHit(kbID, docID, chunks[0], 0.9, nil),
			toolSearchTestResultHit(kbID, docID, chunks[1], 0.8, nil),
		}, nil
	}

	args := searchArguments{Query: "制度", Mode: ToolModeKeyword, Limit: 1}
	first := env.session.searchKnowledge(env.ctx, args)
	require.Equal(t, "ok", first.Status)
	require.Len(t, first.Items, 1)
	require.True(t, first.HasMore)
	require.NotEmpty(t, first.NextCursor)
	require.Len(t, env.kbService.hybridCalls, 1)
	firstItem := toolSearchTestItem(t, first, 0)
	require.Equal(t, 1, firstItem["rank"])

	var state toolSearchCursorState
	require.NoError(t, env.session.decodeCursor(env.ctx, first.NextCursor, &state))
	require.Equal(t, toolSearchCursorKind, state.Kind)
	require.Equal(t, toolSearchCursorVersion, state.Version)
	require.Equal(t, []string{kbID}, state.Targets)
	require.Equal(t, toolSearchDigestString("制度"), state.QueryDigest)
	require.NotEmpty(t, state.AuthDigest)
	require.NotEmpty(t, state.ScopeDigest)

	changedQuery := args
	changedQuery.Query = "其他"
	changedQuery.Cursor = first.NextCursor
	require.Equal(t, "resource_unavailable",
		env.session.searchKnowledge(env.ctx, changedQuery).Status)
	changedMode := args
	changedMode.Mode = ToolModeSemantic
	changedMode.Cursor = first.NextCursor
	require.Equal(t, "resource_unavailable",
		env.session.searchKnowledge(env.ctx, changedMode).Status)
	changedLimit := args
	changedLimit.Limit = 2
	changedLimit.Cursor = first.NextCursor
	require.Equal(t, "resource_unavailable",
		env.session.searchKnowledge(env.ctx, changedLimit).Status)
	require.Len(t, env.kbService.hybridCalls, 1)

	continuedArgs := args
	continuedArgs.Cursor = first.NextCursor
	second := env.session.searchKnowledge(env.ctx, continuedArgs)
	require.Equal(t, "ok", second.Status)
	require.Len(t, second.Items, 1)
	require.False(t, second.HasMore)
	require.Empty(t, second.NextCursor)
	secondItem := toolSearchTestItem(t, second, 0)
	require.Equal(t, 2, secondItem["rank"])
	require.Contains(t, secondItem["text"], "次条制度")
	require.Len(t, env.kbService.hybridCalls, 1)

	repeated := env.session.searchKnowledge(env.ctx, continuedArgs)
	require.Equal(t, "ok", repeated.Status)
	repeatedItem := toolSearchTestItem(t, repeated, 0)
	require.Equal(t, 2, repeatedItem["rank"])
	require.Equal(t, secondItem["text"], repeatedItem["text"])
	require.Equal(t, secondItem["evidence_id"], repeatedItem["evidence_id"])
	require.Len(t, env.kbService.hybridCalls, 1)

	fresh := env.session.searchKnowledge(env.ctx, args)
	require.True(t, fresh.HasMore)
	require.Len(t, env.kbService.hybridCalls, 2)
	require.NoError(t, f.db.Exec("UPDATE knowledges SET document_revision=? WHERE id=?", 2, docID).Error)
	env.documentService.docs[0].DocumentRevision = 2
	versionedArgs := args
	versionedArgs.Cursor = fresh.NextCursor
	versioned := env.session.searchKnowledge(env.ctx, versionedArgs)
	require.Equal(t, "resource_unavailable", versioned.Status)
	require.Len(t, env.kbService.hybridCalls, 2)

	reissued := env.session.searchKnowledge(env.ctx, args)
	require.Equal(t, "ok", reissued.Status)
	require.NotEmpty(t, reissued.NextCursor)
	require.Len(t, env.kbService.hybridCalls, 3)
}

func TestToolSearchSearchOnlySkipsRerankAndClipsExcerpt(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	searchOnly := f.user("searchonly", false)
	kbID := f.kb(owner, "仅检索库")
	f.grant(kbID, owner, SubjectUser, searchOnly.UserID, LevelSearchOnly, false, false)
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", true).Error)
	require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET rerank_id=? WHERE id=1", "rerank-1").Error)
	f.svc.models = &toolSearchTestModelService{models: map[string]*types.Model{
		"embed-1":  {ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsBuiltin: true},
		"rerank-1": {ID: "rerank-1", Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsBuiltin: true},
	}}
	longContent := strings.Repeat("甲", 700)
	docID, chunks := toolSearchTestSeedDocument(t, f, kbID, owner, "长材料", longContent)
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
	env := toolSearchTestNewEnvironment(t, f, searchOnly, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "仅检索库", owner.TenantID, "embed-1"),
	}, docs, chunks)
	env.kbService.hybridFn = func(
		_ context.Context,
		_ string,
		_ types.SearchParams,
	) ([]*types.SearchResult, error) {
		return []*types.SearchResult{
			toolSearchTestResultHit(kbID, docID, chunks[0], 0.7, nil),
		}, nil
	}
	env.kbService.withRerankFn = func(
		context.Context,
		string,
		types.SearchParams,
	) (*types.RetrievalResult, error) {
		require.FailNow(t, "search_only must not call the reranker")
		return nil, nil
	}

	result := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "甲", Mode: ToolModeKeyword,
	})
	require.Equal(t, "ok", result.Status)
	require.Len(t, result.Items, 1)
	require.Len(t, env.kbService.hybridCalls, 1)
	require.Empty(t, env.kbService.rerankCalls)
	require.Len(t, result.Modes, 1)
	require.Equal(t, toolSearchRerankDisabled, result.Modes[0].Rerank)
	require.False(t, result.Modes[0].Degraded)

	item := toolSearchTestItem(t, result, 0)
	text, ok := item["text"].(string)
	require.True(t, ok)
	require.LessOrEqual(t, utf8.RuneCountInString(text), SearchExcerptWindowLimit)
	require.Equal(t, false, item["can_read_context"])
	require.NotEmpty(t, item["evidence_id"])
	require.NotContains(t, item, "document_id")
	require.NotContains(t, item, "chunk_id")
	require.NotContains(t, item, "start")
	require.NotContains(t, item, "end")

	foundSelected := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Reason == toolSearchReasonSelected {
			foundSelected = true
			require.NotNil(t, diagnostic.Score)
			require.InDelta(t, 0.7, *diagnostic.Score, 1e-9)
			require.Nil(t, diagnostic.RerankScore)
		}
	}
	require.True(t, foundSelected)
}

func TestToolSearchReportsRerankDegradation(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "制度库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", true).Error)
	require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET rerank_id=? WHERE id=1", "rerank-1").Error)
	f.svc.models = &toolSearchTestModelService{models: map[string]*types.Model{
		"embed-1":  {ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsBuiltin: true},
		"rerank-1": {ID: "rerank-1", Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsBuiltin: true},
	}}
	docID, chunks := toolSearchTestSeedDocument(t, f, kbID, owner, "制度材料", "混合检索制度")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "制度库", owner.TenantID, "embed-1"),
	}, docs, chunks)
	env.kbService.withRerankFn = func(
		_ context.Context,
		_ string,
		params types.SearchParams,
	) (*types.RetrievalResult, error) {
		require.NotNil(t, params.Rerank)
		require.True(t, params.Rerank.IsEnabled())
		return &types.RetrievalResult{
			Results: []*types.SearchResult{
				toolSearchTestResultHit(kbID, docID, chunks[0], 0.6, nil),
			},
			Meta: types.RetrievalMeta{Rerank: &types.RerankDiagnostics{
				Applied: false, Outcome: types.RerankOutcomeModelError,
				CandidateCount: 1, ResultCount: 1, Error: "upstream unavailable",
			}},
		}, nil
	}

	result := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "混合检索制度", Mode: ToolModeHybrid,
	})
	require.Equal(t, "ok", result.Status)
	require.Len(t, result.Items, 1)
	require.Len(t, result.Modes, 1)
	require.Equal(t, ToolModeHybrid, result.Modes[0].ModeUsed)
	require.Equal(t, toolSearchRerankFallback, result.Modes[0].Rerank)
	require.Equal(t, string(types.RerankOutcomeModelError), result.Modes[0].FallbackReason)
	require.True(t, result.Modes[0].Degraded)
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Reason == toolSearchReasonSelected {
			require.NotNil(t, diagnostic.Score)
			require.InDelta(t, 0.6, *diagnostic.Score, 1e-9)
			require.Nil(t, diagnostic.RerankScore)
		}
	}
}

func TestToolSearchCapsResponseAtThirtySixHundredRunes(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "长文库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", false).Error)
	docs := make([]*types.Knowledge, 0, 8)
	chunks := make([]*types.Chunk, 0, 8)
	docIDs := make([]string, 0, 8)
	for index := 0; index < 8; index++ {
		docID, documentChunks := toolSearchTestSeedDocument(
			t, f, kbID, owner, "长材料"+string(rune('0'+index)), strings.Repeat("甲", 600),
		)
		docIDs = append(docIDs, docID)
		chunks = append(chunks, documentChunks[0])
	}
	require.NoError(t, f.db.Where("id IN ?", docIDs).Find(&docs).Error)
	env := toolSearchTestNewEnvironment(t, f, owner, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "长文库", owner.TenantID, ""),
	}, docs, chunks)
	env.kbService.hybridFn = func(
		_ context.Context,
		_ string,
		_ types.SearchParams,
	) ([]*types.SearchResult, error) {
		out := make([]*types.SearchResult, 0, len(chunks))
		for index, chunk := range chunks {
			out = append(out, toolSearchTestResultHit(kbID, chunk.KnowledgeID, chunk, 1-float64(index)/100, nil))
		}
		return out, nil
	}

	args := searchArguments{Query: "甲", Mode: ToolModeKeyword, Limit: 10}
	first := env.session.searchKnowledge(env.ctx, args)
	require.Equal(t, "ok", first.Status)
	require.Len(t, first.Items, 6)
	require.True(t, first.Truncated)
	require.True(t, first.HasMore)
	require.NotEmpty(t, first.NextCursor)
	total := 0
	for index := range first.Items {
		item := toolSearchTestItem(t, first, index)
		text, ok := item["text"].(string)
		require.True(t, ok)
		total += utf8.RuneCountInString(text)
	}
	require.Equal(t, toolSearchMaxRunes, total)

	secondArgs := args
	secondArgs.Cursor = first.NextCursor
	second := env.session.searchKnowledge(env.ctx, secondArgs)
	require.Equal(t, "ok", second.Status)
	require.Len(t, second.Items, 2)
	require.False(t, second.HasMore)
	require.Empty(t, second.NextCursor)
	require.Len(t, env.kbService.hybridCalls, 1)
}

func TestToolSearchConnectorExcerptNeverReranks(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	kbID := f.kb(owner, "连接器受限库")
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec(
		"UPDATE bank_retrieval SET mode=?, rerank=? WHERE id=1", ToolModeHybrid, true,
	).Error)
	require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET rerank_id=? WHERE id=1", "rerank-1").Error)
	f.svc.models = &toolSearchTestModelService{models: map[string]*types.Model{
		"embed-1":  {ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsBuiltin: true},
		"rerank-1": {ID: "rerank-1", Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsBuiltin: true},
	}}

	docID, chunks := toolSearchTestSeedDocument(
		t, f, kbID, owner, "受限材料", strings.Repeat("甲", 700),
	)
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
	grants := []ToolGrant{{
		KBID: kbID, GrantID: "excerpt-grant", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
		Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge},
		Modes:   []string{ToolModeHybrid}, AllowRerank: true,
	}}
	env := toolSearchTestNewConnectorEnvironment(t, f, owner, &grants, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "连接器受限库", owner.TenantID, "embed-1"),
	}, docs, chunks)
	env.kbService.hybridFn = func(
		ctx context.Context,
		_ string,
		params types.SearchParams,
	) ([]*types.SearchResult, error) {
		require.True(t, types.ReaderVisibility(ctx))
		require.True(t, params.SkipContextEnrichment)
		require.Nil(t, params.Rerank)
		return []*types.SearchResult{
			toolSearchTestResultHit(kbID, docID, chunks[0], 0.8, nil),
		}, nil
	}
	env.kbService.withRerankFn = func(
		context.Context,
		string,
		types.SearchParams,
	) (*types.RetrievalResult, error) {
		require.FailNow(t, "excerpt-only connector access must not call the reranker")
		return nil, nil
	}

	result := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "甲", Mode: ToolModeHybrid,
	})
	require.Equal(t, "ok", result.Status)
	require.Len(t, result.Items, 1)
	require.Len(t, env.kbService.hybridCalls, 1)
	require.Empty(t, env.kbService.rerankCalls)
	require.Len(t, result.Modes, 1)
	require.Equal(t, ToolModeHybrid, result.Modes[0].ModeUsed)
	require.Equal(t, toolSearchRerankDisabled, result.Modes[0].Rerank)
	require.False(t, result.Modes[0].Degraded)
	item := toolSearchTestItem(t, result, 0)
	text, ok := item["text"].(string)
	require.True(t, ok)
	require.LessOrEqual(t, utf8.RuneCountInString(text), SearchExcerptWindowLimit)
	require.Equal(t, false, item["can_read_context"])
	require.NotContains(t, item, "chunk_id")
	require.NotContains(t, item, "document_id")
}

func TestToolSearchHybridFallbackUsesAuthorizedSingleMode(t *testing.T) {
	tests := []struct {
		name          string
		resolvedModes []string
		wantMode      string
		keywordOnly   bool
	}{
		{
			name: "keyword_only_remaining", resolvedModes: []string{ToolModeHybrid, ToolModeKeyword},
			wantMode: ToolModeKeyword, keywordOnly: true,
		},
		{
			name: "semantic_only_remaining", resolvedModes: []string{ToolModeHybrid, ToolModeSemantic},
			wantMode: ToolModeSemantic,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			owner := f.user("owner", false)
			kbID := f.kb(owner, "连接器降级库")
			toolSearchTestSetEngines(t, f, owner.TenantID)
			require.NoError(t, f.db.Exec(
				"UPDATE bank_retrieval SET mode=?, rerank=? WHERE id=1", ToolModeHybrid, false,
			).Error)
			docID, chunks := toolSearchTestSeedDocument(t, f, kbID, owner, "降级材料", "制度条款")
			docs := []*types.Knowledge{}
			require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
			grants := []ToolGrant{{
				KBID: kbID, GrantID: "fallback-grant", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
				Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge},
				Modes:   []string{ToolModeHybrid, ToolModeKeyword, ToolModeSemantic},
			}}
			env := toolSearchTestNewConnectorEnvironment(t, f, owner, &grants, map[string]*types.KnowledgeBase{
				kbID: toolSearchTestPublicKB(kbID, "连接器降级库", owner.TenantID, "embed-1"),
			}, docs, chunks)
			grants = []ToolGrant{{
				KBID: kbID, GrantID: "fallback-grant", Kind: ToolGrantKindPersonal, TenantID: owner.TenantID,
				Actions: []string{ToolActionListDocuments, ToolActionSearchKnowledge},
				Modes:   tc.resolvedModes,
			}}
			env.kbService.hybridFn = func(
				_ context.Context,
				_ string,
				params types.SearchParams,
			) ([]*types.SearchResult, error) {
				if !params.DisableVectorMatch && !params.DisableKeywordsMatch {
					return nil, errors.New("hybrid channel unavailable")
				}
				if tc.keywordOnly {
					require.True(t, params.DisableVectorMatch)
					require.False(t, params.DisableKeywordsMatch)
				} else {
					require.False(t, params.DisableVectorMatch)
					require.True(t, params.DisableKeywordsMatch)
				}
				return []*types.SearchResult{
					toolSearchTestResultHit(kbID, docID, chunks[0], 0.7, nil),
				}, nil
			}

			result := env.session.searchKnowledge(env.ctx, searchArguments{
				Query: "制度", Mode: ToolModeHybrid,
			})
			require.Equal(t, "ok", result.Status)
			require.Len(t, env.kbService.hybridCalls, 2)
			require.Len(t, result.Modes, 1)
			require.Equal(t, tc.wantMode, result.Modes[0].ModeUsed)
			require.True(t, result.Modes[0].Degraded)
			require.Contains(t, result.Modes[0].FallbackReason, "hybrid_channel_unavailable")
		})
	}
}

func TestToolSearchRevalidatesAuthorizationBeforeRerank(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", false)
	reader := f.user("reader", false)
	kbID := f.kb(owner, "可撤回库")
	f.grant(kbID, owner, SubjectUser, reader.UserID, LevelRead, false, false)
	toolSearchTestSetEngines(t, f, owner.TenantID)
	require.NoError(t, f.db.Exec(
		"UPDATE bank_retrieval SET mode=?, rerank=? WHERE id=1", ToolModeHybrid, true,
	).Error)
	require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET rerank_id=? WHERE id=1", "rerank-1").Error)
	f.svc.models = &toolSearchTestModelService{models: map[string]*types.Model{
		"embed-1":  {ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsBuiltin: true},
		"rerank-1": {ID: "rerank-1", Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsBuiltin: true},
	}}

	docID, chunks := toolSearchTestSeedDocument(t, f, kbID, owner, "撤回材料", "制度条款")
	docs := []*types.Knowledge{}
	require.NoError(t, f.db.Where("id=?", docID).Find(&docs).Error)
	env := toolSearchTestNewEnvironment(t, f, reader, map[string]*types.KnowledgeBase{
		kbID: toolSearchTestPublicKB(kbID, "可撤回库", owner.TenantID, "embed-1"),
	}, docs, chunks)
	env.documentService.afterSearch = func() {
		require.NoError(t, f.db.Exec(
			"UPDATE bank_kb_grants SET level=? WHERE kb_id=? AND subject_id=?",
			string(LevelSearchOnly), kbID, reader.UserID,
		).Error)
	}
	env.kbService.hybridFn = func(
		context.Context,
		string,
		types.SearchParams,
	) ([]*types.SearchResult, error) {
		require.FailNow(t, "search must stop after authorization is withdrawn")
		return nil, nil
	}
	env.kbService.withRerankFn = func(
		context.Context,
		string,
		types.SearchParams,
	) (*types.RetrievalResult, error) {
		require.FailNow(t, "reranker must not receive candidates after authorization is withdrawn")
		return nil, nil
	}

	result := env.session.searchKnowledge(env.ctx, searchArguments{
		Query: "制度", Mode: ToolModeHybrid,
	})
	require.Equal(t, "resource_unavailable", result.Status)
	require.Empty(t, result.Items)
	require.Empty(t, env.kbService.hybridCalls)
	require.Empty(t, env.kbService.rerankCalls)
	require.Len(t, result.Modes, 1)
	require.Equal(t, ToolModeHybrid, result.Modes[0].ModeUsed)
}
