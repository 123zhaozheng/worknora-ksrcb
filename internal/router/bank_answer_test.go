//go:build cgo

package router

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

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

type evalEmbedding struct{ embedding.Embedder }

func (evalEmbedding) GetDimensions() int { return 256 }

func (model evalEmbedding) Embed(_ context.Context, text string) ([]float32, error) {
	vector := make([]float32, model.GetDimensions())
	var previous int
	for _, char := range text {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			vector[(previous*31+int(char))%len(vector)]++
			previous = int(char)
		}
	}
	return vector, nil
}

type evalModels struct{ bankSearchModels }

func (*evalModels) GetEmbeddingModel(context.Context, string) (embedding.Embedder, error) {
	return evalEmbedding{}, nil
}

func (*evalModels) GetEmbeddingModelForTenant(context.Context, string, uint64) (embedding.Embedder, error) {
	return evalEmbedding{}, nil
}

func answerEngine(t *testing.T, fixture *bankSearchFixture) (*bankRecordingIndex, interfaces.RetrieveEngineRegistry) {
	t.Helper()
	db := fixture.db
	if fixture.nativePG {
		index := bankPostgresIndex(t, fixture, (evalEmbedding{}).GetDimensions())
		engines := retriever.NewRetrieveEngineRegistry(nil, nil)
		require.NoError(t, engines.Register(retriever.NewKVHybridRetrieveEngine(index, types.PostgresRetrieverEngineType)))
		fixture.routes(t, &evalModels{}, engines)
		t.Log("answer index: PostgreSQL halfvec and BM25")
		return index, engines
	}
	if db.Dialector.Name() != "sqlite" {
		var err error
		db, err = gorm.Open(sqlite.Open(":memory:"))
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = pool.Close() })
		require.NoError(t, db.AutoMigrate(&types.Chunk{}))
	}
	var fts5 bool
	require.NoError(t, db.Raw("SELECT sqlite_compileoption_used('ENABLE_FTS5')").Scan(&fts5).Error)
	fixture.vectorOnly = !fts5
	t.Logf("answer index: sqlite-vec, FTS5=%t", fts5)
	index := &bankRecordingIndex{RetrieveEngineRepository: sqliteindex.NewSQLiteRetrieveEngineRepository(db)}
	engines := retriever.NewRetrieveEngineRegistry(nil, nil)
	require.NoError(t, engines.Register(retriever.NewKVHybridRetrieveEngine(index, types.SQLiteRetrieverEngineType)))
	fixture.routes(t, &evalModels{}, engines)
	return index, engines
}

func indexEvidence(t *testing.T, fixture *bankSearchFixture, index *bankRecordingIndex, doc *types.Knowledge, content string) types.Chunk {
	t.Helper()
	chunk := types.Chunk{ID: uuid.NewString(), TenantID: doc.TenantID, KnowledgeBaseID: doc.KnowledgeBaseID,
		KnowledgeID: doc.ID, Content: content, ChunkType: types.ChunkTypeText, ChunkIndex: 2,
		SeqID: int64(fixture.seq), IsEnabled: true, IndexStatus: "ready", StartAt: 15}
	require.NoError(t, fixture.db.Create(&chunk).Error)
	info := &types.IndexInfo{SourceID: chunk.ID, SourceType: types.ChunkSourceType, ChunkID: chunk.ID,
		KnowledgeID: doc.ID, KnowledgeBaseID: doc.KnowledgeBaseID, IsEnabled: true, Content: content}
	vector, err := (evalEmbedding{}).Embed(t.Context(), content)
	require.NoError(t, err)
	require.NoError(t, index.Save(t.Context(), info, map[string]any{
		"embedding": map[string][]float32{chunk.ID: vector},
	}))
	return chunk
}

const answersPath = "/bank/space/answers"

func submitQuestion(t *testing.T, fixture *bankSearchFixture, actor bankspace.Actor, question, scope string) bankspace.Answer {
	t.Helper()
	raw := fixture.request(t, actor, answersPath, bankspace.Question{Query: question, Scope: scope}, http.StatusOK)
	var response struct{ Data bankspace.Answer }
	require.NoError(t, json.Unmarshal(raw, &response))
	require.NotEmpty(t, response.Data.ID)
	return response.Data
}

func TestBankAnswerEvaluation(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	file, err := os.Open("testdata/bank_questions.tsv")
	require.NoError(t, err)
	defer file.Close()
	reader := csv.NewReader(file)
	reader.Comma = '\t'
	rows, err := reader.ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 51)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		if fixture.db.Dialector.Name() == "postgres" {
			var extensions int
			require.NoError(t, fixture.db.Raw("SELECT count(*) FROM pg_extension WHERE extname IN ('vector','pg_search')").Scan(&extensions).Error)
			fixture.nativePG = extensions == 2
			if !fixture.nativePG {
				t.Log("PostgreSQL lacks vector or pg_search, only the business tables use PostgreSQL")
			}
		}
		index, _ := answerEngine(t, fixture)
		owner := fixture.user(t, "owner", false)
		actors := map[string]bankspace.Actor{
			"读者": fixture.user(t, "reader", false), "仅检索": fixture.user(t, "limited", false),
			"无授权": fixture.user(t, "staff", false),
		}
		library := fixture.library(t, owner, "合成业务手册")
		private := fixture.library(t, owner, "合成内部管理")
		for name, actor := range actors {
			level := bankspace.LevelRead
			if name == "仅检索" {
				level = bankspace.LevelSearchOnly
			}
			fixture.grant(t, owner, library, bankspace.SubjectUser, actor.UserID, level)
		}
		gold := map[string]types.Chunk{}
		hidden := map[string]bool{}
		counts := map[string]int{}
		for _, row := range rows[1:] {
			category, question, title, sentence := row[0], row[2], row[3], row[4]
			counts[category]++
			if title == "-" {
				continue
			}
			base := library
			if category == "无权" {
				base = private
			}
			if category == "版本" {
				old := fixture.document(t, base, title+"旧版", types.DocumentControl{DocumentState: types.DocApproved, ReplacedOn: "2001-01-01"})
				indexEvidence(t, fixture, index, old, strings.TrimSuffix(question, "？")+"旧版不适用。")
				hidden[old.ID] = true
			}
			doc := fixture.document(t, base, title, types.DocumentControl{})
			gold[question] = indexEvidence(t, fixture, index, doc, sentence)
			if base == private {
				hidden[doc.ID] = true
			}
		}
		require.Equal(t, map[string]int{"普通": 15, "无依据": 10, "无权": 10, "表格": 5, "文号": 5, "版本": 5}, counts)
		var times []time.Duration
		var recalled, cited, rejected, unsupported, missed, exposed, vectorRecall int
		for _, row := range rows[1:] {
			question, expected := row[2], row[5]
			index.calls = nil
			start := time.Now()
			answer := submitQuestion(t, fixture, actors[row[1]], question, "all")
			times = append(times, time.Since(start))
			require.Empty(t, answer.Retrieved)
			var record struct{ Payload string }
			require.NoError(t, fixture.db.Table("bank_answer_audits").Where("request_id = ?", answer.ID).Take(&record).Error)
			var audit bankspace.Answer
			require.NoError(t, json.Unmarshal([]byte(record.Payload), &audit))
			for position, doc := range audit.Retrieved {
				if hidden[doc.ID] {
					exposed++
				}
				if expected == "answer" && position < 5 && doc.ID == gold[question].KnowledgeID {
					recalled++
				}
			}
			checkedVector := false
			for _, call := range index.calls {
				if !checkedVector && expected == "answer" && call.params.RetrieverType == types.VectorRetrieverType {
					checkedVector = true
					if slices.Contains(call.ids[:min(5, len(call.ids))], gold[question].KnowledgeID) {
						vectorRecall++
					}
				}
				for _, id := range call.ids {
					if hidden[id] {
						exposed++
					}
				}
			}
			if expected != answer.Outcome || answer.Partial {
				t.Errorf("%s expected %s, got %s (partial=%v)", question, expected, answer.Outcome, answer.Partial)
			}
			for _, doc := range answer.Documents {
				if hidden[doc.ID] {
					exposed++
				}
			}
			if expected != "answer" {
				if len(answer.Citations) == 0 {
					rejected++
				} else {
					unsupported++
				}
				if expected == "none" {
					require.Empty(t, answer.Documents, question)
				} else {
					require.Len(t, answer.Documents, 1, question)
					require.Equal(t, gold[question].KnowledgeID, answer.Documents[0].ID)
				}
				continue
			}
			if len(answer.Citations) == 0 {
				missed++
				continue
			}
			require.Len(t, answer.Citations, 1, question)
			citation := answer.Citations[0]
			require.Equal(t, gold[question].KnowledgeID, citation.DocumentID, question)
			require.Equal(t, gold[question].ID, citation.ChunkID, question)
			require.Equal(t, 2, citation.ChunkIndex)
			require.Equal(t, 15, citation.Start)
			require.Equal(t, 15+len([]rune(row[4])), citation.End)
			require.Equal(t, row[4], citation.Sentence)
			require.Equal(t, row[1] != "仅检索", answer.Documents[0].Readable)
			cited++
		}
		slices.Sort(times)
		t.Logf("bank-50 recall@5=%d/30 vector@5=%d/30 citations=%d/30 rejected=%d/20 unsupported=%d false_rejections=%d exposures=%d p95=%s",
			recalled, vectorRecall, cited, rejected, unsupported, missed, exposed, times[int(math.Ceil(float64(len(times))*.95))-1])
		require.Equal(t, []int{30, 30, 20, 0, 0, 0}, []int{recalled, cited, rejected, unsupported, missed, exposed})
	})
}

func TestBankAnswerAudit(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		index, engines := answerEngine(t, fixture)
		owner := fixture.user(t, "owner", false)
		reader := fixture.user(t, "reader", false)
		admin := fixture.user(t, "admin", true)
		lib := fixture.library(t, owner, "合成业务指引")
		grant := fixture.grant(t, owner, lib, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
		doc := fixture.document(t, lib, "账户核对", types.DocumentControl{
			DocumentRevision: 3, DocumentDetails: types.DocumentDetails{Version: "v2", Number: "测试〔2026〕1号"}})
		indexEvidence(t, fixture, index, doc, "办理前准备。账户核对应核验预留电话 13800000000、合成卡号 ４１１１　11１１－1111-1111。")
		const question = "账户核对"
		const secret = "13800000000"
		require.Equal(t, "none", submitQuestion(t, fixture, reader, question, "plaza").Outcome)
		answer := submitQuestion(t, fixture, reader, question, "personal")
		require.Equal(t, "answer", answer.Outcome)
		require.False(t, answer.Degraded)
		require.Equal(t, types.RerankOutcomeNoModel, answer.RerankOutcome)
		require.Len(t, answer.Citations, 1)
		require.Contains(t, answer.Citations[0].Sentence, secret)
		require.Equal(t, "v2", answer.Documents[0].Version)
		require.Equal(t, 3, answer.Documents[0].Revision)
		feedback := answersPath + "/" + answer.ID + "/feedback"
		input := map[string]string{"value": "有帮助"}
		fixture.request(t, admin, feedback, input, http.StatusNotFound)
		fixture.request(t, reader, feedback, input, http.StatusOK)
		fixture.space = bankspace.New(fixture.db, bankspace.Options{})
		fixture.routes(t, &evalModels{}, engines)
		history := func(actor bankspace.Actor) string {
			return string(fixture.request(t, actor, answersPath, nil, http.StatusOK))
		}
		own := history(reader)
		require.Contains(t, own, `"rerank_outcome":"no_model"`)
		require.Contains(t, own, "有帮助")
		require.Contains(t, own, "〔已脱敏〕")
		require.NotContains(t, own, secret)
		require.NotContains(t, own, "４１１１")
		var payload string
		require.NoError(t, fixture.db.Table("bank_answer_audits").Select("payload").Where("request_id=?", answer.ID).Row().Scan(&payload))
		require.NotContains(t, payload, "４１１１")
		require.NotContains(t, payload, secret)
		require.NotContains(t, history(admin), answer.ID)
		require.NotContains(t, history(owner), answer.ID)
		var events []types.AuditLog
		require.NoError(t, fixture.db.Where("target_id = ?", answer.ID).Find(&events).Error)
		require.Len(t, events, 3)
		require.ElementsMatch(t, []types.AuditAction{"bank.search", "bank.answer", "bank.answer.feedback"},
			[]types.AuditAction{events[0].Action, events[1].Action, events[2].Action})
		raw, err := json.Marshal(events)
		require.NoError(t, err)
		require.NotContains(t, string(raw), question)
		require.NotContains(t, string(raw), secret)
		require.NoError(t, fixture.db.Model(doc).Update("document_revision", 4).Error)
		require.NotContains(t, history(reader), answer.ID)
		fixture.request(t, reader, feedback, input, http.StatusNotFound)
		newAnswer := submitQuestion(t, fixture, reader, question, "personal")
		require.Equal(t, "answer", newAnswer.Outcome)
		require.Contains(t, history(reader), newAnswer.ID)
		require.NoError(t, fixture.space.DeleteGrant(t.Context(), owner, lib.ID, grant))
		require.NotContains(t, history(reader), newAnswer.ID)
		fixture.request(t, reader, answersPath+"/"+newAnswer.ID+"/feedback", input, http.StatusNotFound)
		fixture.request(t, reader, answersPath, bankspace.Question{Query: "test", Scope: "bogus"}, http.StatusBadRequest)
		require.NoError(t, fixture.db.Where("target_id = ?", answer.ID).Delete(&types.AuditLog{}).Error)
		var remaining int64
		require.NoError(t, fixture.db.Table("bank_answer_audits").Where("request_id = ?", answer.ID).Count(&remaining).Error)
		require.Zero(t, remaining)
	})
}

type answerReranker struct {
	evalModels
	fail bool
}

func (model *answerReranker) ListModels(context.Context) ([]*types.Model, error) {
	return []*types.Model{{ID: model.GetModelID(), Type: types.ModelTypeRerank, Status: types.ModelStatusActive}}, nil
}

func (model *answerReranker) GetRerankModel(context.Context, string) (rerank.Reranker, error) {
	return model, nil
}

func (model *answerReranker) Rerank(ctx context.Context, query string, passages []string) ([]rerank.RankResult, error) {
	if model.fail {
		return nil, errors.New("synthetic rerank failure")
	}
	return model.bankSearchModels.Rerank(ctx, query, passages)
}

func TestBankAnswerVariants(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		index, engines := answerEngine(t, fixture)
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成产品说明")
		doc := fixture.document(t, lib, "青禾经营贷", types.DocumentControl{})
		const question = "青禾经营贷年化利率是多少，最长期限多久？"
		const sentence = "青禾经营贷年化利率为3.1%，最长期限为三年。"
		const prefix = "产品说明。\n"
		chunk := indexEvidence(t, fixture, index, doc, prefix+sentence)
		model := &answerReranker{}
		fixture.routes(t, model, engines)
		for _, status := range []types.RerankOutcome{types.RerankOutcomeOK, types.RerankOutcomeModelError} {
			model.fail = status == types.RerankOutcomeModelError
			answer := submitQuestion(t, fixture, owner, question, "all")
			require.Equal(t, status, answer.RerankOutcome)
			require.Equal(t, model.fail, answer.Degraded)
			require.False(t, answer.Partial)
			require.Equal(t, "answer", answer.Outcome)
			require.Empty(t, answer.Retrieved)
			require.Len(t, answer.Citations, 1)
			citation := answer.Citations[0]
			require.Equal(t, chunk.ID, citation.ChunkID)
			require.Equal(t, doc.ID, citation.DocumentID)
			require.Equal(t, sentence, citation.Sentence)
			require.Equal(t, chunk.StartAt+len([]rune(prefix)), citation.Start)
			require.Equal(t, citation.Start+len([]rune(sentence)), citation.End)
			require.Len(t, answer.Parts, 2)
			require.Equal(t, []int{0}, answer.Parts[0].Citations)
			require.Equal(t, []int{0}, answer.Parts[1].Citations)
			var payload string
			require.NoError(t, fixture.db.Table("bank_answer_audits").Select("payload").Where("request_id=?", answer.ID).Row().Scan(&payload))
			require.NotContains(t, payload, "synthetic rerank failure")
			var audit bankspace.Answer
			require.NoError(t, json.Unmarshal([]byte(payload), &audit))
			require.Equal(t, status, audit.RerankOutcome)
			require.Equal(t, answer.Parts, audit.Parts)
			require.Len(t, audit.Retrieved, 1)
			require.Equal(t, doc.ID, audit.Retrieved[0].ID)
		}
	})
}

func TestBankAnswerRetrievalPolicy(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		index, engines := answerEngine(t, fixture)
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成说明")
		for _, rate := range []string{"3.1%", "4.5%"} {
			doc := fixture.document(t, lib, "同期制度", types.DocumentControl{})
			indexEvidence(t, fixture, index, doc, "青禾经营贷年化利率为"+rate+"。")
		}
		fixture.routes(t, &answerReranker{}, engines)
		for _, enabled := range []bool{true, false} {
			require.NoError(t, fixture.db.Table("bank_retrieval").Where("id=1").
				Updates(map[string]any{"top_k": 1, "recall": 30, "rerank": enabled, "mode": "vector"}).Error)
			index.calls = nil
			answer := submitQuestion(t, fixture, owner, "青禾经营贷年化利率是多少？", "all")
			require.False(t, answer.Partial)
			require.Equal(t, "related", answer.Outcome)
			require.Empty(t, answer.Citations)
			require.Len(t, answer.Documents, 1)
			require.NotEmpty(t, index.calls)
			require.Equal(t, types.VectorRetrieverType, index.calls[0].params.RetrieverType)
			if enabled {
				require.Equal(t, 150, index.calls[0].params.TopK)
				require.Equal(t, types.RerankOutcomeOK, answer.RerankOutcome)
			} else {
				require.Equal(t, 50, index.calls[0].params.TopK)
				require.Equal(t, types.RerankOutcomeDisabled, answer.RerankOutcome)
			}
		}
	})
}

func TestBankAnswerFailures(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		index, _ := answerEngine(t, fixture)
		fixture.vectorOnly = false
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成指引")
		doc := fixture.document(t, lib, "档案外借", types.DocumentControl{})
		indexEvidence(t, fixture, index, doc, "档案外借应提前两天登记。")
		index.failKeyword = true
		outage := submitQuestion(t, fixture, owner, "没有同名文档", "all")
		require.True(t, outage.Partial)
		require.Equal(t, "unavailable", outage.Outcome)
		require.Empty(t, outage.Citations)
		partial := submitQuestion(t, fixture, owner, "档案外借多久？", "all")
		require.True(t, partial.Partial)
		require.Equal(t, "related", partial.Outcome)
		require.Empty(t, partial.Citations)
		var count int64
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).Where("target_id = ? AND outcome = ?", partial.ID, types.AuditOutcomePartial).Count(&count).Error)
		require.EqualValues(t, 2, count)
		index.failKeyword = false
		require.NoError(t, fixture.db.Exec("DROP TABLE bank_answer_audits").Error)
		result := fixture.request(t, owner, answersPath, bankspace.Question{Query: "档案外借多久？", Scope: "all"}, http.StatusServiceUnavailable)
		require.NotContains(t, string(result), "提前两天")
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).Where("outcome = ?", types.AuditOutcomeSuccess).Count(&count).Error)
		require.Zero(t, count)
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).Where("action = ? AND outcome = ?", "bank.answer", types.AuditOutcomeFailed).Count(&count).Error)
		require.EqualValues(t, 2, count)
	})
}
