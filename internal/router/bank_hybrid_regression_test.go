//go:build cgo

package router

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	sqliteindex "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	sqlitevec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

var bankRegisterVec sync.Once

type bankRecall struct {
	params types.RetrieveParams
	ids    []string
}

type bankRecordingIndex struct {
	interfaces.RetrieveEngineRepository
	mu    sync.Mutex
	calls []bankRecall
}

func (index *bankRecordingIndex) Retrieve(ctx context.Context, params types.RetrieveParams) ([]*types.RetrieveResult, error) {
	results, err := index.RetrieveEngineRepository.Retrieve(ctx, params)
	call := bankRecall{params: params}
	for _, result := range results {
		for _, hit := range result.Results {
			call.ids = append(call.ids, hit.KnowledgeID)
		}
	}
	index.mu.Lock()
	index.calls = append(index.calls, call)
	index.mu.Unlock()
	return results, err
}

type bankQueryEmbedder struct {
	embedding.Embedder
	queries []string
}

func (model *bankQueryEmbedder) GetDimensions() int { return 2 }

func (model *bankQueryEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	model.queries = append(model.queries, text)
	return []float32{1, 0}, nil
}

type bankSearchModels struct {
	interfaces.ModelService
	embedder bankQueryEmbedder
	passages []string
}

func (model *bankSearchModels) GetModelName() string { return "synthetic-rerank" }
func (model *bankSearchModels) GetModelID() string   { return "synthetic-rerank" }

func (model *bankSearchModels) GetEmbeddingModel(context.Context, string) (embedding.Embedder, error) {
	return &model.embedder, nil
}

func (model *bankSearchModels) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	return &types.Model{ID: id, Type: types.ModelTypeRerank, Status: types.ModelStatusActive}, nil
}

func (model *bankSearchModels) ListModels(context.Context) ([]*types.Model, error) {
	return nil, nil
}

func (model *bankSearchModels) GetRerankModel(context.Context, string) (rerank.Reranker, error) {
	return model, nil
}

func (model *bankSearchModels) Rerank(_ context.Context, _ string, passages []string) ([]rerank.RankResult, error) {
	model.passages = append(model.passages, passages...)
	ranks := make([]rerank.RankResult, len(passages))
	for position := range passages {
		ranks[position] = rerank.RankResult{Index: position, RelevanceScore: 0.98}
	}
	return ranks, nil
}

func TestBankRegressionHybridSearch(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		indexDB := fixture.db
		if indexDB.Dialector.Name() != "sqlite" {
			var err error
			indexDB, err = gorm.Open(sqlite.Open(":memory:"))
			require.NoError(t, err)
			pool, err := indexDB.DB()
			require.NoError(t, err)
			pool.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = pool.Close() })
			require.NoError(t, indexDB.AutoMigrate(&types.Chunk{}))
		}
		index := &bankRecordingIndex{RetrieveEngineRepository: sqliteindex.NewSQLiteRetrieveEngineRepository(indexDB)}
		engines := retriever.NewRetrieveEngineRegistry(nil, nil)
		require.NoError(t, engines.Register(retriever.NewKVHybridRetrieveEngine(index, types.SQLiteRetrieverEngineType)))
		model := &bankSearchModels{}
		fixture.routes(t, model, engines)
		owner := fixture.user(t, "owner", false)
		searcher := fixture.user(t, "searcher", false)
		base := fixture.library(t, owner, "清算制度")
		private := fixture.library(t, owner, "清算内部记录")
		grant := fixture.grant(t, owner, base, bankspace.SubjectUser, searcher.UserID, bankspace.LevelSearchOnly)

		titles := map[string]string{}
		add := func(lib *types.KnowledgeBase, title, text string, policy types.DocumentControl, vector []float32) types.Chunk {
			t.Helper()
			doc := fixture.document(t, lib, title, policy)
			titles[doc.ID] = title
			chunk := types.Chunk{ID: uuid.NewString(), TenantID: lib.TenantID, KnowledgeBaseID: lib.ID,
				KnowledgeID: doc.ID, Content: text, ContextHeader: "第二章 操作时限", ChunkType: types.ChunkTypeText,
				SeqID: int64(fixture.seq), IsEnabled: true, IndexStatus: "ready"}
			require.NoError(t, fixture.db.Create(&chunk).Error)
			info := &types.IndexInfo{SourceID: chunk.ID, SourceType: types.ChunkSourceType, ChunkID: chunk.ID,
				KnowledgeID: doc.ID, KnowledgeBaseID: lib.ID, IsEnabled: true, Content: chunk.EmbeddingContent()}
			require.NoError(t, index.Save(t.Context(), info, map[string]any{
				"embedding": map[string][]float32{chunk.ID: vector},
			}))
			return chunk
		}
		queryVector := []float32{1, 0}
		semantic := add(base, "异地汇兑办法", "异地款项须在当日十六时前复核。", types.DocumentControl{}, []float32{0.8, 0.6})
		literal := add(base, "清算对账规程", "跨行清算须在次日九时前对账。", types.DocumentControl{}, []float32{0, 1})
		pending := add(base, "清算规程送审稿", "跨行清算暂定十五时截止。", types.DocumentControl{
			DocumentFeatures: types.RequireReview, DocumentState: types.DocReview,
		}, queryVector)
		expired := add(base, "清算规程旧版", "跨行清算原定十二时截止。", types.DocumentControl{
			DocumentFeatures: types.ManageDates, DocumentState: types.DocApproved, ValidThrough: "2001-01-01",
		}, queryVector)
		memo := add(private, "清算复盘记录", "跨行清算内部例会定于周五。", types.DocumentControl{}, queryVector)
		t.Logf("SQLite index: vector=%s keyword=%s review=%s expired=%s private=%s",
			semantic.KnowledgeID, literal.KnowledgeID, pending.KnowledgeID, expired.KnowledgeID, memo.KnowledgeID)

		search := types.SearchParams{QueryText: bankSearchTerm, VectorThreshold: 0.5,
			MatchCount: 3, DisableKeywordsMatch: true, Rerank: &types.RerankOptions{ModelID: model.GetModelID()}}
		check := func(t *testing.T, actor bankspace.Actor, lib *types.KnowledgeBase, params types.SearchParams, want ...types.Chunk) {
			t.Helper()
			index.calls = nil
			model.passages = nil
			model.embedder.queries = nil
			var payload any = params
			if params.Rerank == nil {
				payload = map[string]any{"query_text": params.QueryText, "match_count": params.MatchCount}
			}
			raw := fixture.request(t, actor, "/knowledge-bases/"+lib.ID+"/hybrid-search", payload, http.StatusOK)
			require.Equal(t, []string{params.QueryText}, model.embedder.queries)
			var response struct {
				Success bool                 `json:"success"`
				Data    []types.SearchResult `json:"data"`
				Meta    types.RetrievalMeta  `json:"meta"`
			}
			require.NoError(t, json.Unmarshal(raw, &response))
			require.True(t, response.Success)
			var legs []types.RetrieverType
			for _, call := range index.calls {
				t.Logf("%s KBs=%v document filter=%v candidates=%v", call.params.RetrieverType,
					call.params.KnowledgeBaseIDs, call.params.KnowledgeIDs, call.ids)
				require.Equal(t, []string{lib.ID}, call.params.KnowledgeBaseIDs)
				require.Equal(t, params.QueryText, call.params.Query)
				if call.params.RetrieverType == types.VectorRetrieverType {
					require.Equal(t, queryVector, call.params.Embedding)
					require.Equal(t, params.VectorThreshold, call.params.Threshold)
				}
				legs = append(legs, call.params.RetrieverType)
				if lib.ID == private.ID {
					require.Equal(t, []string{memo.KnowledgeID}, call.ids)
					continue
				}
				require.NotContains(t, call.ids, memo.KnowledgeID)
				if call.params.RetrieverType == types.VectorRetrieverType {
					require.Contains(t, call.ids, semantic.KnowledgeID)
					if params.VectorThreshold > 0 {
						require.NotContains(t, call.ids, literal.KnowledgeID)
					} else {
						require.Contains(t, call.ids, literal.KnowledgeID)
					}
				} else {
					require.Contains(t, call.ids, literal.KnowledgeID)
					require.NotContains(t, call.ids, semantic.KnowledgeID)
				}
			}
			expectedLegs := []types.RetrieverType{types.VectorRetrieverType}
			if !params.DisableKeywordsMatch {
				expectedLegs = append(expectedLegs, types.KeywordsRetrieverType)
			}
			require.ElementsMatch(t, expectedLegs, legs)
			require.Len(t, response.Data, len(want))
			expected := map[string]types.Chunk{}
			passageIDs := map[string]string{}
			var expectedPassages []string
			for _, chunk := range want {
				expected[chunk.ID] = chunk
				passage := titles[chunk.KnowledgeID] + "\n\n" + chunk.ContextHeader + "\n\n" + chunk.Content
				expectedPassages = append(expectedPassages, passage)
				passageIDs[passage] = chunk.KnowledgeID
			}
			for _, hit := range response.Data {
				require.Contains(t, expected, hit.ID)
				chunk := expected[hit.ID]
				delete(expected, hit.ID)
				require.Equal(t, lib.ID, hit.KnowledgeBaseID)
				require.Equal(t, chunk.KnowledgeID, hit.KnowledgeID)
				require.Equal(t, titles[chunk.KnowledgeID], hit.KnowledgeTitle)
				require.Equal(t, chunk.Content, hit.Content)
			}
			require.Empty(t, expected)
			if params.Rerank != nil {
				require.NotNil(t, response.Meta.Rerank)
				require.Equal(t, len(want), response.Meta.Rerank.CandidateCount)
				require.Equal(t, len(want), response.Meta.Rerank.ResultCount)
			}
			switch {
			case params.Rerank == nil:
				require.Nil(t, response.Meta.Rerank)
				require.Empty(t, model.passages)
			case params.Rerank.ModelID == "":
				require.Equal(t, types.RerankOutcomeNoModel, response.Meta.Rerank.Outcome)
				require.Empty(t, model.passages)
			default:
				require.Equal(t, types.RerankOutcomeOK, response.Meta.Rerank.Outcome)
				require.ElementsMatch(t, expectedPassages, model.passages)
				var rerankedIDs []string
				for _, passage := range model.passages {
					rerankedIDs = append(rerankedIDs, passageIDs[passage])
				}
				t.Logf("reranked documents=%v", rerankedIDs)
			}
			if lib.ID == base.ID {
				for _, hidden := range []types.Chunk{pending, expired, memo} {
					require.NotContains(t, string(raw), hidden.KnowledgeID)
					require.NotContains(t, string(raw), titles[hidden.KnowledgeID])
					require.NotContains(t, string(raw), hidden.Content)
				}
			}
		}
		t.Run("owner", func(t *testing.T) { check(t, owner, private, search, memo) })
		t.Run("vector", func(t *testing.T) { check(t, searcher, base, search, semantic) })
		t.Run("hybrid", func(t *testing.T) {
			var fts5 bool
			require.NoError(t, indexDB.Raw("SELECT sqlite_compileoption_used('ENABLE_FTS5')").Scan(&fts5).Error)
			if !fts5 {
				t.Skip("run with -tags sqlite_fts5 for vector and keyword fusion")
			}
			params := search
			params.DisableKeywordsMatch = false
			check(t, searcher, base, params, semantic, literal)
			t.Run("homepage", func(t *testing.T) {
				check(t, searcher, base, types.SearchParams{QueryText: bankSearchTerm, MatchCount: 3}, semantic, literal)
			})
		})
		t.Run("no_rerank_model", func(t *testing.T) {
			params := search
			params.Rerank = &types.RerankOptions{}
			check(t, searcher, base, params, semantic)
		})
		require.NoError(t, fixture.space.DeleteGrant(t.Context(), owner, base.ID, grant))
		index.calls = nil
		model.passages = nil
		model.embedder.queries = nil
		fixture.request(t, searcher, "/knowledge-bases/"+base.ID+"/hybrid-search", search, http.StatusForbidden)
		require.Empty(t, index.calls)
		require.Empty(t, model.passages)
		require.Empty(t, model.embedder.queries)
	})
}
