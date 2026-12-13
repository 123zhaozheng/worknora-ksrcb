//go:build cgo

package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/application/repository"
	pgindex "github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	sqliteindex "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/bankspace"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	sqlitevec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

var bankRegisterVec sync.Once

type bankRecall struct {
	params types.RetrieveParams
	ids    []string
}

type bankRecordingIndex struct {
	interfaces.RetrieveEngineRepository
	mu          sync.Mutex
	calls       []bankRecall
	afterRecall func()
	failKeyword bool
}

func (index *bankRecordingIndex) Retrieve(ctx context.Context, params types.RetrieveParams) ([]*types.RetrieveResult, error) {
	if index.failKeyword && params.RetrieverType == types.KeywordsRetrieverType {
		return nil, errors.New("synthetic keyword store unavailable")
	}
	results, err := index.RetrieveEngineRepository.Retrieve(ctx, params)
	call := bankRecall{params: params}
	for _, result := range results {
		for _, hit := range result.Results {
			call.ids = append(call.ids, hit.KnowledgeID)
		}
	}
	index.mu.Lock()
	index.calls = append(index.calls, call)
	if index.afterRecall != nil {
		index.afterRecall()
	}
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
	embedder    bankQueryEmbedder
	passages    []string
	afterRerank func()
}

func (model *bankSearchModels) GetModelName() string { return "synthetic-rerank" }
func (model *bankSearchModels) GetModelID() string   { return "synthetic-rerank" }

func (model *bankSearchModels) GetEmbeddingModel(context.Context, string) (embedding.Embedder, error) {
	return &model.embedder, nil
}

func (model *bankSearchModels) GetEmbeddingModelForTenant(context.Context, string, uint64) (embedding.Embedder, error) {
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
	if model.afterRerank != nil {
		model.afterRerank()
	}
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
		hidden := []types.Chunk{pending, expired}
		for _, state := range []struct {
			title  string
			fields map[string]any
		}{
			{"已停用", map[string]any{"enable_status": "disabled"}},
			{"尚未完成", map[string]any{"parse_status": types.ParseStatusFinalizing}},
			{"解析取消", map[string]any{"parse_status": types.ParseStatusCancelled}},
			{"手工草稿", map[string]any{"type": "manual", "metadata": `{"status":"draft"}`}},
		} {
			chunk := add(base, state.title, bankSearchTerm+state.title, types.DocumentControl{}, queryVector)
			require.NoError(t, fixture.db.Model(&types.Knowledge{}).Where("id=?", chunk.KnowledgeID).Updates(state.fields).Error)
			hidden = append(hidden, chunk)
		}
		unready := add(base, "待索引", "跨行清算尚未同步。", types.DocumentControl{}, queryVector)
		require.NoError(t, fixture.db.Model(&types.Chunk{}).Where("id=?", unready.ID).Update("index_status", "processing").Error)
		hidden = append(hidden, unready)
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
					require.Equal(t, []string{memo.KnowledgeID}, call.params.KnowledgeIDs)
					require.Equal(t, []string{memo.KnowledgeID}, call.ids)
					continue
				}
				require.ElementsMatch(t, []string{semantic.KnowledgeID, literal.KnowledgeID}, call.params.KnowledgeIDs)
				for _, excluded := range hidden {
					require.NotContains(t, call.ids, excluded.KnowledgeID)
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
				if actor == searcher {
					require.Empty(t, hit.KnowledgeFilename)
					require.Empty(t, hit.MatchedContent)
					require.Empty(t, hit.KnowledgeSource)
					require.Empty(t, hit.Metadata)
				}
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
				for _, excluded := range append(hidden, memo) {
					require.NotContains(t, string(raw), excluded.KnowledgeID)
					require.NotContains(t, string(raw), titles[excluded.KnowledgeID])
					require.NotContains(t, string(raw), excluded.Content)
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
		request := func(t *testing.T, actor bankspace.Actor, params types.SearchParams) ([]types.SearchResult, *types.RerankDiagnostics) {
			t.Helper()
			index.calls, model.passages, model.embedder.queries = nil, nil, nil
			raw := fixture.request(t, actor, "/knowledge-bases/"+base.ID+"/hybrid-search", params, http.StatusOK)
			var result struct {
				Data []types.SearchResult `json:"data"`
				Meta types.RetrievalMeta  `json:"meta"`
			}
			require.NoError(t, json.Unmarshal(raw, &result))
			return result.Data, result.Meta.Rerank
		}
		t.Run("empty_intersection", func(t *testing.T) {
			params := search
			params.KnowledgeIDs = []string{pending.KnowledgeID, expired.KnowledgeID, memo.KnowledgeID}
			results, diag := request(t, searcher, params)
			require.Empty(t, results)
			require.NotNil(t, diag)
			require.Equal(t, types.RerankOutcomeNoCandidates, diag.Outcome)
			require.Empty(t, index.calls)
			require.Empty(t, model.passages)
			require.Empty(t, model.embedder.queries)
		})
		t.Run("batch_intersection", func(t *testing.T) {
			params := search
			params.KnowledgeBaseIDs = []string{base.ID, private.ID}
			params.KnowledgeIDs = []string{semantic.KnowledgeID, semantic.KnowledgeID, pending.KnowledgeID, memo.KnowledgeID}
			results, diag := request(t, owner, params)
			require.Len(t, index.calls, 1)
			require.ElementsMatch(t, params.KnowledgeBaseIDs, index.calls[0].params.KnowledgeBaseIDs)
			require.ElementsMatch(t, []string{semantic.KnowledgeID, memo.KnowledgeID}, index.calls[0].params.KnowledgeIDs)
			require.ElementsMatch(t, []string{semantic.KnowledgeID, memo.KnowledgeID}, index.calls[0].ids)
			require.Len(t, results, 2)
			require.Equal(t, 2, diag.ResultCount)
			require.Len(t, model.passages, 2)

			params.KnowledgeIDs = []string{pending.KnowledgeID, memo.KnowledgeID}
			results, _ = request(t, owner, params)
			require.Len(t, index.calls, 1)
			require.Equal(t, []string{private.ID}, index.calls[0].params.KnowledgeBaseIDs)
			require.Equal(t, []string{memo.KnowledgeID}, index.calls[0].params.KnowledgeIDs)
			require.Len(t, results, 1)
			require.Equal(t, memo.ID, results[0].ID)
		})
		t.Run("batch_grant_withdrawn", func(t *testing.T) {
			reader := fixture.user(t, "colleague", false)
			fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
			temporary := fixture.grant(t, owner, private, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
			params := search
			params.KnowledgeBaseIDs = []string{base.ID, private.ID}
			results, _ := request(t, reader, params)
			require.Len(t, results, 2)
			require.NoError(t, fixture.space.DeleteGrant(t.Context(), owner, private.ID, temporary))
			index.calls, model.passages, model.embedder.queries = nil, nil, nil
			fixture.request(t, reader, "/knowledge-bases/"+base.ID+"/hybrid-search", params, http.StatusNotFound)
			require.Empty(t, index.calls)
			require.Empty(t, model.passages)
			require.Empty(t, model.embedder.queries)
		})
		t.Run("leave_group", func(t *testing.T) {
			group, err := fixture.space.CreateGroup(t.Context(), owner, "汇兑轮岗组")
			require.NoError(t, err)
			require.NoError(t, fixture.space.AddGroupMember(t.Context(), owner, group.ID, searcher.UserID, "member"))
			fixture.grant(t, owner, base, bankspace.SubjectGroup, group.ID, bankspace.LevelRead)
			results, _ := request(t, searcher, search)
			require.Len(t, results, 1)
			require.Equal(t, "异地汇兑办法.pdf", results[0].KnowledgeFilename)
			require.NoError(t, fixture.space.RemoveGroupMember(t.Context(), owner, group.ID, searcher.UserID))
			results, _ = request(t, searcher, search)
			require.Len(t, results, 1)
			require.Equal(t, semantic.ID, results[0].ID)
			require.Empty(t, results[0].KnowledgeFilename)
		})
		t.Run("cross_tenant_batch", func(t *testing.T) {
			personal := fixture.library(t, searcher, "本人业务手册")
			local := add(personal, "办理清单", "跨行清算资料一览。", types.DocumentControl{}, queryVector)
			params := search
			params.SkipContextEnrichment = true
			params.KnowledgeBaseIDs = []string{base.ID, personal.ID}
			params.KnowledgeIDs = []string{semantic.KnowledgeID, local.KnowledgeID, memo.KnowledgeID}
			results, _ := request(t, searcher, params)
			require.Len(t, index.calls, 2)
			want := map[string]string{base.ID: semantic.KnowledgeID, personal.ID: local.KnowledgeID}
			for _, call := range index.calls {
				require.Len(t, call.params.KnowledgeBaseIDs, 1)
				id := call.params.KnowledgeBaseIDs[0]
				require.Equal(t, []string{want[id]}, call.params.KnowledgeIDs)
				require.Equal(t, []string{want[id]}, call.ids)
				delete(want, id)
			}
			require.Empty(t, want)
			require.Len(t, results, 2)
			for _, hit := range results {
				if hit.ID == local.ID {
					require.Equal(t, "办理清单.pdf", hit.KnowledgeFilename)
				} else {
					require.Equal(t, semantic.ID, hit.ID)
					require.Empty(t, hit.KnowledgeFilename)
				}
			}
		})
		t.Run("store_capabilities", func(t *testing.T) {
			index.calls = nil
			ctx, libraries := bankHybridService(t, fixture, model, index, types.QdrantRetrieverEngineType, owner, true)
			_, err := libraries.HybridSearch(ctx, private.ID, search)
			appErr, ok := apperrors.IsAppError(err)
			require.True(t, ok)
			require.Equal(t, map[string]string{"reason": "retrieval_scope_unsupported"}, appErr.Details)
			require.Empty(t, index.calls)
			ctx, libraries = bankHybridService(t, fixture, model, index, types.QdrantRetrieverEngineType, owner, false)
			results, err := libraries.HybridSearch(ctx, private.ID, search)
			require.NoError(t, err)
			require.Len(t, results, 1)
			require.Equal(t, memo.ID, results[0].ID)
			require.Len(t, index.calls, 1)
			require.Empty(t, index.calls[0].params.KnowledgeIDs)
		})
		t.Run("incomplete_store", func(t *testing.T) {
			params := search
			params.DisableKeywordsMatch = false
			index.calls, model.passages = nil, nil
			index.failKeyword = true
			defer func() { index.failKeyword = false }()
			raw := fixture.request(t, searcher, "/knowledge-bases/"+base.ID+"/hybrid-search", params, http.StatusServiceUnavailable)
			require.Contains(t, string(raw), "retrieval_scope_unavailable")
			require.NotContains(t, string(raw), "synthetic keyword store unavailable")
			require.Len(t, index.calls, 1)
			require.Equal(t, []string{semantic.KnowledgeID}, index.calls[0].ids)
			require.Empty(t, model.passages)
		})
		if fixture.db.Dialector.Name() == "postgres" {
			t.Run("native_postgres", func(t *testing.T) {
				bankPostgresHybrid(t, fixture, searcher, base.ID, semantic, literal, hidden)
			})
		}
		t.Run("revoke_before_rerank", func(t *testing.T) {
			reader := fixture.user(t, "reader", false)
			id := fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
			var revokeErr error
			index.afterRecall = func() { revokeErr = fixture.space.DeleteGrant(t.Context(), owner, base.ID, id) }
			defer func() { index.afterRecall = nil }()
			results, diag := request(t, reader, search)
			require.NoError(t, revokeErr)
			require.Len(t, index.calls, 1)
			require.Equal(t, []string{semantic.KnowledgeID}, index.calls[0].ids)
			require.Empty(t, model.passages)
			require.Empty(t, results)
			require.Zero(t, diag.CandidateCount)
		})
		t.Run("recheck_after_rerank", func(t *testing.T) {
			reader := fixture.user(t, "reviewer", false)
			id := fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
			params := search
			params.SkipContextEnrichment = true
			defer func() { model.afterRerank = nil }()
			for _, change := range []func(){
				func() {
					require.NoError(t, fixture.db.Model(&types.Chunk{}).Where("id=?", semantic.ID).
						Update("content_revision", 1).Error)
				},
				func() {
					require.NoError(t, fixture.db.Table("knowledges").Where("id=?", semantic.KnowledgeID).
						Update("document_revision", 1).Error)
				},
				func() { require.NoError(t, fixture.space.DeleteGrant(t.Context(), owner, base.ID, id)) },
			} {
				model.afterRerank = change
				results, diag := request(t, reader, params)
				require.Len(t, model.passages, 1)
				require.Empty(t, results)
				require.Equal(t, 1, diag.CandidateCount)
				require.Zero(t, diag.ResultCount)
			}
		})
		t.Run("downgrade_after_rerank", func(t *testing.T) {
			reader := fixture.user(t, "staff", false)
			id := fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
			long := add(base, "清算时限", "跨行清算见[原文](https://example.invalid/file)"+strings.Repeat("甲", 300)+"结束。",
				types.DocumentControl{}, queryVector)
			params := search
			params.KnowledgeIDs = []string{long.KnowledgeID}
			model.afterRerank = func() {
				level := bankspace.LevelSearchOnly
				_, err := fixture.space.UpdateGrant(t.Context(), owner, base.ID, id, bankspace.GrantPatch{Level: &level})
				require.NoError(t, err)
			}
			defer func() { model.afterRerank = nil }()
			results, diag := request(t, reader, params)
			require.Len(t, results, 1)
			require.Equal(t, 1, diag.ResultCount)
			require.Equal(t, long.ID, results[0].ID)
			require.Len(t, []rune(results[0].Content), 200)
			require.Contains(t, results[0].Content, bankSearchTerm)
			raw, err := json.Marshal(results)
			require.NoError(t, err)
			for _, forbidden := range []string{"example.invalid", "结束。", ".pdf"} {
				require.NotContains(t, string(raw), forbidden)
			}
		})
		require.NoError(t, fixture.space.DeleteGrant(t.Context(), owner, base.ID, grant))
		index.calls = nil
		model.passages = nil
		model.embedder.queries = nil
		fixture.request(t, searcher, "/knowledge-bases/"+base.ID+"/hybrid-search", search, http.StatusForbidden)
		var deniedCount int64
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).
			Where("action = ? AND actor_user_id = ? AND request_path = ? AND outcome = ?",
				"bank.search", searcher.UserID, "/api/v1/knowledge-bases/:id/hybrid-search", types.AuditOutcomeFailed).
			Count(&deniedCount).Error)
		require.Positive(t, deniedCount)
		require.Empty(t, index.calls)
		require.Empty(t, model.passages)
		require.Empty(t, model.embedder.queries)
	})
}

func bankHybridService(t *testing.T, fixture *bankSearchFixture, model *bankSearchModels, index *bankRecordingIndex,
	engine types.RetrieverEngineType, actor bankspace.Actor, wrap bool,
) (context.Context, interfaces.KnowledgeBaseService) {
	t.Helper()
	engines := retriever.NewRetrieveEngineRegistry(nil, nil)
	require.NoError(t, engines.Register(retriever.NewKVHybridRetrieveEngine(index, engine)))
	libraries := repository.NewKnowledgeBaseRepository(fixture.db)
	docs := repository.NewKnowledgeRepository(fixture.db)
	chunks := repository.NewChunkRepository(fixture.db)
	shareRepo := repository.NewKBShareRepository(fixture.db)
	shares := service.NewKBShareService(shareRepo, repository.NewOrganizationRepository(fixture.db), libraries, docs, chunks, nil)
	if wrap {
		shares = bankspace.WrapShares(shares, fixture.space)
	}
	bases := service.NewKnowledgeBaseService(libraries, docs, chunks, shareRepo, shares, model, engines,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	tenant := &types.Tenant{ID: actor.TenantID}
	for _, kind := range []types.RetrieverType{types.VectorRetrieverType, types.KeywordsRetrieverType} {
		tenant.RetrieverEngines.Engines = append(tenant.RetrieverEngines.Engines,
			types.RetrieverEngineParams{RetrieverEngineType: engine, RetrieverType: kind})
	}
	ctx := types.WithCaller(t.Context(), types.Caller{TenantID: actor.TenantID, UserID: actor.UserID, Role: types.TenantRoleContributor})
	ctx = types.WithExecutionTenant(ctx, actor.TenantID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb), bases
}

func bankPostgresIndex(t *testing.T, fixture *bankSearchFixture, dimension int) *bankRecordingIndex {
	t.Helper()
	var schema string
	require.NoError(t, fixture.db.Raw("SELECT current_schema()").Scan(&schema).Error)
	require.Regexp(t, "^enroll_[0-9a-f]{32}$", schema)
	var extensions int
	require.NoError(t, fixture.db.Raw("SELECT count(*) FROM pg_extension WHERE extname IN ('vector','pg_search')").Scan(&extensions).Error)
	if extensions != 2 {
		t.Skip("native PostgreSQL retrieval requires vector and pg_search on the disposable server")
	}
	dsn, err := url.Parse(os.Getenv("KXZ_TEST_PG_DSN"))
	require.NoError(t, err)
	options := dsn.Query()
	options.Set("search_path", schema+",public")
	dsn.RawQuery = options.Encode()
	db, err := gorm.Open(postgres.Open(dsn.String()))
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	var current string
	require.NoError(t, db.Raw("SELECT current_schema()").Scan(&current).Error)
	require.Equal(t, schema, current)
	require.NoError(t, db.Exec(`CREATE TABLE embeddings (
		id serial PRIMARY KEY, created_at timestamptz, updated_at timestamptz, source_id varchar(64),
		source_type integer, chunk_id varchar(64), knowledge_id varchar(64), knowledge_base_id varchar(64), tag_id text,
		content text, dimension integer, embedding halfvec, is_enabled boolean, UNIQUE(source_id, source_type))`).Error)
	require.NoError(t, db.Exec(`CREATE INDEX regression_bm25 ON embeddings
		USING bm25 (id, knowledge_base_id, content, knowledge_id, chunk_id)
		WITH (key_field='id', text_fields='{"content":{"tokenizer":{"type":"chinese_lindera"}}}')`).Error)
	require.NoError(t, db.Exec(fmt.Sprintf(`CREATE INDEX regression_hnsw ON embeddings
		USING hnsw ((embedding::halfvec(%d)) halfvec_cosine_ops) WHERE dimension=%d`, dimension, dimension)).Error)
	t.Setenv("AUTO_MIGRATE", "false")
	return &bankRecordingIndex{RetrieveEngineRepository: pgindex.NewPostgresRetrieveEngineRepository(db)}
}

func bankPostgresHybrid(t *testing.T, fixture *bankSearchFixture, actor bankspace.Actor, kbID string,
	semantic, literal types.Chunk, hidden []types.Chunk,
) {
	t.Helper()
	index := bankPostgresIndex(t, fixture, 2)
	for _, chunk := range append([]types.Chunk{semantic, literal}, hidden...) {
		vector := []float32{1, 0}
		switch chunk.ID {
		case semantic.ID:
			vector = []float32{0.8, 0.6}
		case literal.ID:
			vector = []float32{0, 1}
		}
		info := &types.IndexInfo{SourceID: chunk.ID, SourceType: types.ChunkSourceType, ChunkID: chunk.ID,
			KnowledgeID: chunk.KnowledgeID, KnowledgeBaseID: kbID, IsEnabled: true, Content: chunk.EmbeddingContent()}
		require.NoError(t, index.Save(t.Context(), info, map[string]any{"embedding": map[string][]float32{chunk.ID: vector}}))
	}
	generated := &types.IndexInfo{SourceID: semantic.ID + "-q1", SourceType: types.ChunkSourceType, ChunkID: semantic.ID,
		KnowledgeID: semantic.KnowledgeID, KnowledgeBaseID: kbID, IsEnabled: true, Content: "跨行清算如何办理？"}
	require.NoError(t, index.Save(t.Context(), generated, map[string]any{
		"embedding": map[string][]float32{generated.SourceID: {1, 0}},
	}))
	model := &bankSearchModels{}
	ctx, libraries := bankHybridService(t, fixture, model, index, types.PostgresRetrieverEngineType, actor, true)
	params := types.SearchParams{QueryText: bankSearchTerm, VectorThreshold: 0.5, MatchCount: 3,
		KnowledgeBaseIDs: []string{kbID}, SkipContextEnrichment: true, Rerank: &types.RerankOptions{ModelID: model.GetModelID()}}
	result, err := libraries.HybridSearchWithRerank(ctx, kbID, params)
	require.NoError(t, err)
	require.Len(t, index.calls, 2)
	want := map[types.RetrieverType]string{types.VectorRetrieverType: semantic.KnowledgeID, types.KeywordsRetrieverType: literal.KnowledgeID}
	for _, call := range index.calls {
		require.Equal(t, []string{kbID}, call.params.KnowledgeBaseIDs)
		require.ElementsMatch(t, []string{semantic.KnowledgeID, literal.KnowledgeID}, call.params.KnowledgeIDs)
		require.Equal(t, []string{want[call.params.RetrieverType]}, call.ids)
		delete(want, call.params.RetrieverType)
	}
	require.Empty(t, want)
	require.Len(t, model.passages, 2)
	require.Len(t, result.Results, 2)
	require.ElementsMatch(t, []string{semantic.ID, literal.ID}, []string{result.Results[0].ID, result.Results[1].ID})
}

func TestBankRegressionPostgresKeywordLogs(t *testing.T) {
	var output bytes.Buffer
	appLog := logrus.New()
	appLog.SetOutput(&output)
	appLog.SetLevel(logrus.DebugLevel)
	ctx := context.WithValue(t.Context(), types.LoggerContextKey, logrus.NewEntry(appLog))
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               gormlogger.New(log.New(&output, "", 0), gormlogger.Config{LogLevel: gormlogger.Info}),
	})
	require.NoError(t, err)
	index := pgindex.NewPostgresRetrieveEngineRepository(db)
	mock.ExpectQuery("SELECT .*FROM pg_catalog.pg_proc").
		WillReturnRows(sqlmock.NewRows([]string{"score_function"}).AddRow("paradedb.score"))
	params := types.RetrieveParams{RetrieverType: types.KeywordsRetrieverType, Query: "合成清算批号甲辰九号", TopK: 3}
	cause := errors.New("synthetic database detail " + params.Query)
	for _, failure := range []error{nil, gorm.ErrRecordNotFound, cause} {
		query := mock.ExpectQuery(`SELECT .*FROM "embeddings"`).WithArgs(params.Query, true, params.TopK)
		if failure == nil {
			query.WillReturnRows(sqlmock.NewRows([]string{"id", "score"}))
		} else {
			query.WillReturnError(failure)
		}
		_, err := index.Retrieve(ctx, params)
		if failure == cause {
			require.ErrorIs(t, err, cause)
			require.NotContains(t, err.Error(), params.Query)
		} else {
			require.NoError(t, err)
		}
	}
	require.NoError(t, mock.ExpectationsWereMet())
	require.Contains(t, output.String(), "Keywords retrieval failed")
	require.NotContains(t, output.String(), params.Query)
	require.NotContains(t, output.String(), "synthetic database detail")
}
