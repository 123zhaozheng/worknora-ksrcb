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
	"sync"
	"testing"
	"time"
	"unicode"

	sqliteindex "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/models/chat"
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

const (
	syntheticChatModelID      = "synthetic-chat"
	syntheticEmbeddingModelID = "synthetic-embedding"
	syntheticRerankModelID    = "synthetic-rerank"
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

type bankSyntheticClaim struct {
	Text     string   `json:"text"`
	Evidence []string `json:"evidence"`
}

type bankSyntheticOutput struct {
	Claims  []bankSyntheticClaim `json:"claims"`
	Missing []string             `json:"missing"`
}

type bankChatPlan struct {
	tool          string
	keyword       string
	claims        []string
	splitEvidence bool
	noClaims      bool
}

type bankChatStub struct {
	mu       sync.Mutex
	plan     bankChatPlan
	disabled bool
	options  []chat.ChatOptions
	receipts []string
}

func newBankChatStub() *bankChatStub {
	return &bankChatStub{}
}

func (stub *bankChatStub) setPlan(plan bankChatPlan) {
	plan.claims = append([]string(nil), plan.claims...)
	stub.mu.Lock()
	stub.plan = plan
	stub.mu.Unlock()
}

func (stub *bankChatStub) setAvailable(available bool) {
	stub.mu.Lock()
	stub.disabled = !available
	stub.mu.Unlock()
}

func (stub *bankChatStub) available() bool {
	if stub == nil {
		return false
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return !stub.disabled
}

func (stub *bankChatStub) streamCount() int {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return len(stub.options)
}

func (stub *bankChatStub) lastOptions() (chat.ChatOptions, bool) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.options) == 0 {
		return chat.ChatOptions{}, false
	}
	return stub.options[len(stub.options)-1], true
}

func (stub *bankChatStub) optionsSnapshot() []chat.ChatOptions {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return append([]chat.ChatOptions(nil), stub.options...)
}

func (stub *bankChatStub) seenReceipts() []string {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return append([]string(nil), stub.receipts...)
}

func (*bankChatStub) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	return nil, errors.New("synthetic chat must use ChatStream")
}

func (stub *bankChatStub) ChatStream(
	_ context.Context,
	messages []chat.Message,
	opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	stub.mu.Lock()
	plan := stub.plan
	plan.claims = append([]string(nil), plan.claims...)
	disabled := stub.disabled
	if opts == nil {
		stub.options = append(stub.options, chat.ChatOptions{})
	} else {
		stub.options = append(stub.options, *opts)
	}
	if len(messages) > 0 && messages[len(messages)-1].Role == "tool" {
		stub.receipts = append(stub.receipts, messages[len(messages)-1].Content)
	}
	stub.mu.Unlock()
	if disabled {
		return nil, errors.New("synthetic chat unavailable")
	}
	frames, err := syntheticChatFrames(plan, messages)
	if err != nil {
		return nil, err
	}
	stream := make(chan types.StreamResponse, len(frames))
	for _, frame := range frames {
		stream <- frame
	}
	close(stream)
	return stream, nil
}

func (*bankChatStub) GetModelName() string { return syntheticChatModelID }
func (*bankChatStub) GetModelID() string   { return syntheticChatModelID }

func syntheticChatFrames(plan bankChatPlan, messages []chat.Message) ([]types.StreamResponse, error) {
	if len(messages) == 0 {
		return nil, errors.New("synthetic chat received no messages")
	}
	last := messages[len(messages)-1]
	switch last.Role {
	case "user":
		question, catalog, err := parseSyntheticPrompt(last.Content)
		if err != nil {
			return nil, err
		}
		if plan.tool == bankspace.ToolActionListDocuments {
			handle, ok := syntheticLibraryHandle(catalog, bankspace.ToolActionListDocuments)
			if !ok {
				return nil, errors.New("synthetic agent received no listable library")
			}
			args := map[string]any{"kb_id": handle}
			if plan.keyword != "" {
				args["keyword"] = plan.keyword
			}
			return syntheticToolFrames(syntheticToolCall("bank-list", bankspace.ToolActionListDocuments, args)), nil
		}
		return syntheticToolFrames(syntheticToolCall(
			"bank-search", bankspace.ToolActionSearchKnowledge, map[string]any{"query": question},
		)), nil
	case "tool":
		if last.Name == bankspace.ToolActionListDocuments {
			return syntheticFinalFrames(syntheticClaimsOutput(nil)), nil
		}
		var receipt syntheticToolReceipt
		if err := json.Unmarshal([]byte(last.Content), &receipt); err != nil {
			return nil, err
		}
		return syntheticFinalFrames(syntheticClaimsOutput(syntheticEvidenceClaims(plan, receipt))), nil
	default:
		return nil, errors.New("synthetic chat received an unexpected role")
	}
}

func parseSyntheticPrompt(content string) (string, string, error) {
	const catalogMarker = "本轮目录回执："
	const questionMarker = "本轮问题："
	catalogAt := strings.Index(content, catalogMarker)
	questionAt := strings.LastIndex(content, questionMarker)
	if catalogAt < 0 || questionAt < catalogAt || questionAt <= catalogAt+len(catalogMarker) {
		return "", "", errors.New("synthetic agent prompt is missing its catalog or question")
	}
	catalog := strings.TrimSpace(content[catalogAt+len(catalogMarker) : questionAt])
	var payload struct {
		Question string `json:"question"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(content[questionAt+len(questionMarker):])), &payload); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(payload.Question) == "" {
		return "", "", errors.New("synthetic agent prompt has an empty question")
	}
	return payload.Question, catalog, nil
}

func syntheticLibraryHandle(catalog, action string) (string, bool) {
	var receipt struct {
		Items []struct {
			KBID           string   `json:"kb_id"`
			AllowedActions []string `json:"allowed_actions"`
		} `json:"items"`
	}
	if json.Unmarshal([]byte(catalog), &receipt) != nil {
		return "", false
	}
	for _, item := range receipt.Items {
		if item.KBID != "" && slices.Contains(item.AllowedActions, action) {
			return item.KBID, true
		}
	}
	return "", false
}

type syntheticToolReceipt struct {
	Status string           `json:"status"`
	Items  []map[string]any `json:"items"`
}

type syntheticEvidenceItem struct {
	ID   string
	Text string
}

func syntheticEvidenceClaims(plan bankChatPlan, receipt syntheticToolReceipt) []bankSyntheticClaim {
	if plan.noClaims || receipt.Status != "ok" {
		return nil
	}
	var items []syntheticEvidenceItem
	for _, raw := range receipt.Items {
		id, _ := raw["evidence_id"].(string)
		text, _ := raw["text"].(string)
		if id != "" && strings.TrimSpace(text) != "" {
			items = append(items, syntheticEvidenceItem{ID: id, Text: text})
		}
	}
	if len(items) == 0 {
		return nil
	}
	if plan.splitEvidence {
		sentence := syntheticLongestSentence(items[0].Text)
		parts := strings.Split(sentence, "，")
		claims := make([]bankSyntheticClaim, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part != "" {
				claims = append(claims, bankSyntheticClaim{Text: part, Evidence: []string{items[0].ID}})
			}
		}
		return claims
	}
	if len(plan.claims) > 0 {
		claims := make([]bankSyntheticClaim, 0, len(plan.claims))
		for _, wanted := range plan.claims {
			wanted = strings.TrimSpace(wanted)
			for _, item := range items {
				if wanted != "" && strings.Contains(strings.TrimSpace(item.Text), wanted) {
					claims = append(claims, bankSyntheticClaim{Text: wanted, Evidence: []string{item.ID}})
					break
				}
			}
		}
		return claims
	}
	for _, item := range items {
		if sentence := syntheticLongestSentence(item.Text); sentence != "" {
			return []bankSyntheticClaim{{Text: sentence, Evidence: []string{item.ID}}}
		}
	}
	return nil
}

func syntheticLongestSentence(text string) string {
	fields := strings.FieldsFunc(text, func(char rune) bool {
		switch char {
		case '\n', '\r', '。', '！', '？', '!', '?', '；', ';':
			return true
		default:
			return false
		}
	})
	best := ""
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if len([]rune(field)) > len([]rune(best)) {
			best = field
		}
	}
	return best
}

func syntheticClaimsOutput(claims []bankSyntheticClaim) string {
	if claims == nil {
		claims = []bankSyntheticClaim{}
	}
	raw, _ := json.Marshal(bankSyntheticOutput{Claims: claims, Missing: []string{}})
	return string(raw)
}

func syntheticToolCall(id, name string, args map[string]any) types.LLMToolCall {
	encoded, _ := json.Marshal(args)
	return types.LLMToolCall{
		ID:   id,
		Type: "function",
		Function: types.FunctionCall{
			Name:      name,
			Arguments: string(encoded),
		},
	}
}

func syntheticToolFrames(call types.LLMToolCall) []types.StreamResponse {
	usage := types.TokenUsage{PromptTokens: 10, CompletionTokens: 1, TotalTokens: 11}
	return []types.StreamResponse{
		{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			FinishReason: "tool_calls",
			ToolCalls:    []types.LLMToolCall{call},
		},
		{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			FinishReason: "tool_calls",
			ToolCalls:    []types.LLMToolCall{call},
			Usage:        &usage,
		},
	}
}

func syntheticFinalFrames(content string) []types.StreamResponse {
	usage := types.TokenUsage{PromptTokens: 12, CompletionTokens: 2, TotalTokens: 14}
	return []types.StreamResponse{
		{ResponseType: types.ResponseTypeAnswer, Content: content},
		{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			FinishReason: "stop",
			Usage:        &usage,
		},
	}
}

type evalModels struct {
	bankSearchModels
	chat *bankChatStub
}

func newEvalModels() *evalModels {
	return &evalModels{chat: newBankChatStub()}
}

func syntheticModels() []*types.Model {
	return []*types.Model{
		{
			ID: syntheticChatModelID, Name: syntheticChatModelID, Type: types.ModelTypeKnowledgeQA,
			Status: types.ModelStatusActive, IsBuiltin: true,
		},
		{
			ID: syntheticEmbeddingModelID, Name: syntheticEmbeddingModelID, Type: types.ModelTypeEmbedding,
			Status: types.ModelStatusActive, IsBuiltin: true,
			Parameters: types.ModelParameters{EmbeddingParameters: types.EmbeddingParameters{Dimension: (evalEmbedding{}).GetDimensions()}},
		},
		{
			ID: syntheticRerankModelID, Name: syntheticRerankModelID, Type: types.ModelTypeRerank,
			Status: types.ModelStatusActive, IsBuiltin: true,
		},
	}
}

func (*evalModels) ListModels(context.Context) ([]*types.Model, error) {
	return syntheticModels(), nil
}

func (*evalModels) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	for _, model := range syntheticModels() {
		if model.ID == id {
			return model, nil
		}
	}
	return nil, errors.New("synthetic model unavailable: " + id)
}

func (models *evalModels) GetEmbeddingModel(ctx context.Context, id string) (embedding.Embedder, error) {
	model, err := models.GetModelByID(ctx, id)
	if err != nil || model.Type != types.ModelTypeEmbedding {
		return nil, errors.New("synthetic embedding model unavailable")
	}
	return evalEmbedding{}, nil
}

func (models *evalModels) GetEmbeddingModelForTenant(
	ctx context.Context,
	id string,
	_ uint64,
) (embedding.Embedder, error) {
	return models.GetEmbeddingModel(ctx, id)
}

func (models *evalModels) GetRerankModel(ctx context.Context, id string) (rerank.Reranker, error) {
	model, err := models.GetModelByID(ctx, id)
	if err != nil || model.Type != types.ModelTypeRerank {
		return nil, errors.New("synthetic rerank model unavailable")
	}
	return &models.bankSearchModels, nil
}

func (models *evalModels) GetChatModel(ctx context.Context, id string) (chat.Chat, error) {
	model, err := models.GetModelByID(ctx, id)
	if err != nil || model.Type != types.ModelTypeKnowledgeQA || !models.chat.available() {
		return nil, errors.New("synthetic chat model unavailable")
	}
	return models.chat, nil
}

type answerReranker struct {
	evalModels
	fail bool
}

func (model *answerReranker) ListModels(context.Context) ([]*types.Model, error) {
	return []*types.Model{{
		ID: syntheticRerankModelID, Name: syntheticRerankModelID, Type: types.ModelTypeRerank,
		Status: types.ModelStatusActive, IsBuiltin: true,
	}}, nil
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

func configureBankModels(t *testing.T, fixture *bankSearchFixture, rerankID string) {
	t.Helper()
	require.NoError(t, fixture.db.Table("bank_model_policy").Where("id = 1").Updates(map[string]any{
		"revision":     1,
		"text_id":      syntheticChatModelID,
		"embedding_id": syntheticEmbeddingModelID,
		"rerank_id":    rerankID,
	}).Error)
	require.NoError(t, fixture.db.Exec("DELETE FROM bank_model_profile WHERE model_id = ?", syntheticChatModelID).Error)
	require.NoError(t, fixture.db.Exec(
		"INSERT INTO bank_model_profile (model_id, temperature, top_p) VALUES (?, ?, ?)",
		syntheticChatModelID, 0.35, 0.88,
	).Error)
}

func answerEngine(t *testing.T, fixture *bankSearchFixture) (*bankRecordingIndex, interfaces.RetrieveEngineRegistry) {
	t.Helper()
	return answerEngineWithModels(t, fixture, newEvalModels(), syntheticRerankModelID)
}

func answerEngineWithModels(
	t *testing.T,
	fixture *bankSearchFixture,
	models interfaces.ModelService,
	rerankID string,
) (*bankRecordingIndex, interfaces.RetrieveEngineRegistry) {
	t.Helper()
	configureBankModels(t, fixture, rerankID)
	db := fixture.db
	if fixture.nativePG {
		index := bankPostgresIndex(t, fixture, (evalEmbedding{}).GetDimensions())
		engines := retriever.NewRetrieveEngineRegistry(nil, nil)
		require.NoError(t, engines.Register(retriever.NewKVHybridRetrieveEngine(index, types.PostgresRetrieverEngineType)))
		fixture.routes(t, models, engines)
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
	fixture.routes(t, models, engines)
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

const (
	answersPath        = "/bank/space/answers"
	answerStreamPath   = answersPath + "/stream"
	evaluationRowCount = 50
)

type bankQuestionRequest struct {
	Query     string `json:"query"`
	Scope     string `json:"scope"`
	RequestID string `json:"request_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

func submitQuestion(t *testing.T, fixture *bankSearchFixture, actor bankspace.Actor, question, scope string) bankspace.Answer {
	t.Helper()
	raw := fixture.request(t, actor, answersPath, bankspace.Question{Query: question, Scope: scope}, http.StatusOK)
	var response struct{ Data bankspace.Answer }
	require.NoError(t, json.Unmarshal(raw, &response))
	require.NotEmpty(t, response.Data.ID)
	return response.Data
}

func parseBankAnswerStream(t *testing.T, raw []byte, requestID string) []bankspace.AnswerEvent {
	t.Helper()
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	var events []bankspace.AnswerEvent
	for _, block := range strings.Split(normalized, "\n\n") {
		if strings.TrimSpace(block) == "" {
			continue
		}
		var eventName string
		var dataLines []string
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "event:"):
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				value := strings.TrimPrefix(line, "data:")
				value = strings.TrimPrefix(value, " ")
				dataLines = append(dataLines, value)
			}
		}
		if len(dataLines) == 0 {
			continue
		}
		require.NotEmpty(t, eventName, block)
		var event bankspace.AnswerEvent
		require.NoError(t, json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &event))
		require.Equal(t, eventName, event.Kind, block)
		require.Equal(t, requestID, event.RequestID)
		require.Equal(t, len(events)+1, event.Seq)
		events = append(events, event)
	}
	return events
}

type bankAttemptRow struct {
	Tool   string
	Status string
	Detail string
}

type bankAttemptDetail struct {
	ActualModes []struct {
		KBID           string `json:"kb_id"`
		ModeUsed       string `json:"mode_used"`
		Rerank         string `json:"rerank"`
		FallbackReason string `json:"fallback_reason"`
		Degraded       bool   `json:"degraded"`
	} `json:"actual_modes"`
	Candidates []struct {
		KBID       string `json:"kb_id"`
		DocumentID string `json:"document_id"`
		ChunkID    string `json:"chunk_id"`
		Reason     string `json:"reason"`
		Rank       int    `json:"rank"`
	} `json:"candidates"`
	Sent []struct {
		EvidenceID string `json:"evidence_id"`
		DocumentID string `json:"document_id"`
		ChunkID    string `json:"chunk_id"`
	} `json:"sent"`
}

func bankToolAttempts(t *testing.T, fixture *bankSearchFixture, requestID string) []bankAttemptRow {
	t.Helper()
	var rows []bankAttemptRow
	require.NoError(t, fixture.db.Table("bank_agent_tool_attempts").
		Select("tool, status, detail").
		Where("request_id = ?", requestID).
		Order("seq").
		Find(&rows).Error)
	return rows
}

func bankDecodeAttemptDetail(t *testing.T, raw string) bankAttemptDetail {
	t.Helper()
	var detail bankAttemptDetail
	require.NoError(t, json.Unmarshal([]byte(raw), &detail))
	return detail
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
	require.Len(t, rows, evaluationRowCount+1)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		if fixture.db.Dialector.Name() == "postgres" {
			var extensions int
			require.NoError(t, fixture.db.Raw("SELECT count(*) FROM pg_extension WHERE extname IN ('vector','pg_search')").Scan(&extensions).Error)
			fixture.nativePG = extensions == 2
			if !fixture.nativePG {
				t.Log("PostgreSQL lacks vector or pg_search, only the business tables use PostgreSQL")
			}
		}
		models := newEvalModels()
		index, _ := answerEngineWithModels(t, fixture, models, syntheticRerankModelID)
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
		hiddenChunks := map[string]bool{}
		hiddenSnippets := []string{}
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
				old := fixture.document(t, base, title+"旧版", types.DocumentControl{
					DocumentState: types.DocApproved, ReplacedOn: "2001-01-01",
				})
				oldChunk := indexEvidence(t, fixture, index, old, strings.TrimSuffix(question, "？")+"旧版不适用。")
				hidden[old.ID] = true
				hiddenChunks[oldChunk.ID] = true
				hiddenSnippets = append(hiddenSnippets, oldChunk.Content)
			}
			doc := fixture.document(t, base, title, types.DocumentControl{})
			chunk := indexEvidence(t, fixture, index, doc, sentence)
			gold[question] = chunk
			if base == private {
				hidden[doc.ID] = true
				hiddenChunks[chunk.ID] = true
				hiddenSnippets = append(hiddenSnippets, chunk.Content)
			}
		}
		require.Equal(t, map[string]int{"普通": 15, "无依据": 10, "无权": 10, "表格": 5, "文号": 5, "版本": 5}, counts)
		var times []time.Duration
		var recalled, cited, rejected, unsupported, missed, exposed, vectorRecall int
		for _, row := range rows[1:] {
			actorName, question, title, sentence, expected := row[1], row[2], row[3], row[4], row[5]
			switch expected {
			case "answer":
				models.chat.setPlan(bankChatPlan{claims: []string{sentence}})
			case "related":
				models.chat.setPlan(bankChatPlan{tool: bankspace.ToolActionListDocuments, keyword: title})
			default:
				models.chat.setPlan(bankChatPlan{noClaims: true})
			}
			models.bankSearchModels.passages = nil
			index.calls = nil
			start := time.Now()
			answer := submitQuestion(t, fixture, actors[actorName], question, "all")
			times = append(times, time.Since(start))
			require.Empty(t, answer.Retrieved)
			var record struct{ Payload string }
			require.NoError(t, fixture.db.Table("bank_answer_audits").Where("request_id = ?", answer.ID).Take(&record).Error)
			var audit bankspace.Answer
			require.NoError(t, json.Unmarshal([]byte(record.Payload), &audit))
			for _, doc := range audit.Documents {
				if hidden[doc.ID] {
					exposed++
				}
			}
			for _, citation := range audit.Citations {
				if hidden[citation.DocumentID] || hiddenChunks[citation.ChunkID] {
					exposed++
				}
			}
			for hiddenID := range hidden {
				if strings.Contains(record.Payload, hiddenID) {
					exposed++
				}
			}
			for _, attempt := range bankToolAttempts(t, fixture, answer.ID) {
				detail := bankDecodeAttemptDetail(t, attempt.Detail)
				for _, candidate := range detail.Candidates {
					if hidden[candidate.DocumentID] || hiddenChunks[candidate.ChunkID] {
						exposed++
					}
				}
				for _, sent := range detail.Sent {
					if hidden[sent.DocumentID] || hiddenChunks[sent.ChunkID] {
						exposed++
					}
				}
			}
			for _, passage := range models.bankSearchModels.passages {
				for _, hiddenSnippet := range hiddenSnippets {
					if strings.Contains(passage, hiddenSnippet) {
						exposed++
					}
				}
			}
			for _, receipt := range models.chat.seenReceipts() {
				for _, hiddenSnippet := range hiddenSnippets {
					if strings.Contains(receipt, hiddenSnippet) {
						exposed++
					}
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
				for _, id := range slices.Concat(call.ids, call.params.KnowledgeIDs) {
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
					require.Equal(t, actorName != "仅检索", answer.Documents[0].Readable)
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
			require.Equal(t, 15+len([]rune(sentence)), citation.End)
			require.Equal(t, sentence, citation.Sentence)
			require.Len(t, answer.Documents, 1, question)
			require.Equal(t, actorName != "仅检索", answer.Documents[0].Readable)
			require.Len(t, answer.Parts, 1, question)
			require.Equal(t, []int{0}, answer.Parts[0].Citations)
			require.Contains(t, answer.GeneratedAnswer, "[1]")
			recalled++
			cited++
		}
		slices.Sort(times)
		t.Logf("bank-50 citations=%d/30 vector@5=%d/30 rejected=%d/20 unsupported=%d false_rejections=%d exposures=%d p95=%s",
			cited, vectorRecall, rejected, unsupported, missed, exposed, times[int(math.Ceil(float64(len(times))*.95))-1])
		require.Equal(t, []int{30, 30, 20, 0, 0, 0}, []int{recalled, cited, rejected, unsupported, missed, exposed})
	})
}

func TestBankAnswerAudit(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		// An empty slot still resolves a single deployed reranker. Exercise
		// the no_model audit path with a catalogue that has none.
		models := fakeModels{
			ModelService: newEvalModels(),
			list: slices.DeleteFunc(syntheticModels(), func(model *types.Model) bool {
				return model.Type == types.ModelTypeRerank
			}),
		}
		index, engines := answerEngineWithModels(t, fixture, models, "")
		owner := fixture.user(t, "owner", false)
		reader := fixture.user(t, "reader", false)
		admin := fixture.user(t, "admin", true)
		lib := fixture.library(t, owner, "合成业务指引")
		grant := fixture.grant(t, owner, lib, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
		doc := fixture.document(t, lib, "账户核对", types.DocumentControl{
			DocumentRevision: 3, DocumentDetails: types.DocumentDetails{Version: "v2", Number: "测试〔2026〕1号"},
		})
		const prefix = "办理前准备。"
		const content = prefix + "账户核对应核验预留电话 13800000000、合成卡号 ４１１１　11１１－1111-1111。"
		chunk := indexEvidence(t, fixture, index, doc, content)
		const question = "账户核对"
		const secret = "13800000000"
		require.Equal(t, "none", submitQuestion(t, fixture, reader, question, "plaza").Outcome)
		answer := submitQuestion(t, fixture, reader, question, "personal")
		require.Equal(t, "answer", answer.Outcome)
		require.False(t, answer.Degraded)
		require.Equal(t, types.RerankOutcomeNoModel, answer.RerankOutcome)
		require.Len(t, answer.Citations, 1)
		require.Equal(t, chunk.StartAt+len([]rune(prefix)), answer.Citations[0].Start)
		require.Equal(t, chunk.StartAt+len([]rune(content)), answer.Citations[0].End)
		require.NotContains(t, answer.Citations[0].Sentence, secret)
		require.NotContains(t, answer.Citations[0].Sentence, "４１１１")
		require.True(t, strings.Contains(answer.Citations[0].Sentence, "＊") ||
			strings.Contains(answer.Citations[0].Sentence, "〔已脱敏〕"))
		require.NotContains(t, answer.GeneratedAnswer, secret)
		require.Len(t, answer.Documents, 1)
		require.Equal(t, "v2", answer.Documents[0].Version)
		require.Equal(t, 3, answer.Documents[0].Revision)
		feedback := answersPath + "/" + answer.ID + "/feedback"
		input := map[string]string{"value": "有帮助"}
		fixture.request(t, admin, feedback, input, http.StatusNotFound)
		fixture.request(t, reader, feedback, input, http.StatusOK)
		fixture.routes(t, models, engines)
		history := func(actor bankspace.Actor) string {
			return string(fixture.request(t, actor, answersPath, nil, http.StatusOK))
		}
		own := history(reader)
		require.Contains(t, own, `"rerank_outcome":"no_model"`)
		require.Contains(t, own, "有帮助")
		require.True(t, strings.Contains(own, "＊") || strings.Contains(own, "〔已脱敏〕"))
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

func TestBankAnswerVariants(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		models := newEvalModels()
		models.chat.setPlan(bankChatPlan{splitEvidence: true})
		reranker := &answerReranker{evalModels: *models}
		index, _ := answerEngineWithModels(t, fixture, reranker, syntheticRerankModelID)
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成产品说明")
		doc := fixture.document(t, lib, "青禾经营贷", types.DocumentControl{})
		const question = "青禾经营贷年化利率是多少，最长期限多久？"
		const sentence = "青禾经营贷年化利率为3.1%，最长期限为三年。"
		const prefix = "产品说明。\n"
		chunk := indexEvidence(t, fixture, index, doc, prefix+sentence)
		for _, status := range []types.RerankOutcome{types.RerankOutcomeOK, types.RerankOutcomeModelError} {
			reranker.fail = status == types.RerankOutcomeModelError
			answer := submitQuestion(t, fixture, owner, question, "all")
			require.Equal(t, status, answer.RerankOutcome)
			require.Equal(t, reranker.fail, answer.Degraded)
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
			require.Contains(t, answer.GeneratedAnswer, "3.1%")
			require.Contains(t, answer.GeneratedAnswer, "三年")
			var payload string
			require.NoError(t, fixture.db.Table("bank_answer_audits").Select("payload").Where("request_id=?", answer.ID).Row().Scan(&payload))
			require.NotContains(t, payload, "synthetic rerank failure")
			var audit bankspace.Answer
			require.NoError(t, json.Unmarshal([]byte(payload), &audit))
			require.Equal(t, status, audit.RerankOutcome)
			require.Equal(t, answer.Parts, audit.Parts)
			require.Len(t, audit.Documents, 1)
			require.Equal(t, doc.ID, audit.Documents[0].ID)
			require.Empty(t, audit.Retrieved)
		}
	})
}

func TestBankAnswerRetrievalPolicy(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		models := newEvalModels()
		index, _ := answerEngineWithModels(t, fixture, models, syntheticRerankModelID)
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成说明")
		documents := map[string]types.Knowledge{}
		for _, rate := range []string{"3.1%", "4.5%"} {
			doc := fixture.document(t, lib, "同期制度"+rate, types.DocumentControl{})
			indexEvidence(t, fixture, index, doc, "青禾经营贷年化利率为"+rate+"。")
			documents[rate] = *doc
		}
		for _, enabled := range []bool{true, false} {
			require.NoError(t, fixture.db.Table("bank_retrieval").Where("id=1").
				Updates(map[string]any{"top_k": 1, "recall": 30, "rerank": enabled, "mode": "vector"}).Error)
			index.calls = nil
			answer := submitQuestion(t, fixture, owner, "青禾经营贷年化利率是多少？", "all")
			require.False(t, answer.Partial)
			require.Equal(t, "answer", answer.Outcome)
			require.Len(t, answer.Citations, 1)
			require.Len(t, answer.Documents, 1)
			citation := answer.Citations[0]
			matchedRate := ""
			for rate := range documents {
				if strings.Contains(citation.Sentence, rate) {
					require.Empty(t, matchedRate)
					matchedRate = rate
				}
			}
			require.NotEmpty(t, matchedRate)
			require.Equal(t, documents[matchedRate].ID, citation.DocumentID)
			require.NotEmpty(t, index.calls)
			require.Equal(t, types.VectorRetrieverType, index.calls[0].params.RetrieverType)
			require.NotNil(t, answer.Retrieval)
			require.Equal(t, "vector", answer.Retrieval.Mode)
			require.Equal(t, 1, answer.Retrieval.TopK)
			require.Equal(t, 30, answer.Retrieval.Recall)
			require.Equal(t, enabled, answer.Retrieval.Rerank)
			if enabled {
				require.Equal(t, 150, index.calls[0].params.TopK)
				require.Equal(t, types.RerankOutcomeOK, answer.RerankOutcome)
			} else {
				require.Equal(t, 50, index.calls[0].params.TopK)
				require.Equal(t, types.RerankOutcomeDisabled, answer.RerankOutcome)
			}
			require.False(t, answer.Degraded)
		}
	})
}

func TestBankAnswerJSONAndStreamSameSource(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		models := newEvalModels()
		index, _ := answerEngineWithModels(t, fixture, models, syntheticRerankModelID)
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成操作规范")
		doc := fixture.document(t, lib, "跨行清算操作细则", types.DocumentControl{})
		indexEvidence(t, fixture, index, doc, "跨行清算须在十六时前完成。")
		const question = "跨行清算几点？"

		jsonAnswer := submitQuestion(t, fixture, owner, question, "all")
		require.Equal(t, "answer", jsonAnswer.Outcome)
		require.NotEmpty(t, jsonAnswer.GeneratedAnswer)

		requestID := uuid.NewString()
		response := fixture.serve(t, owner, http.MethodPost, answerStreamPath, bankQuestionRequest{
			Query: question, Scope: "all", RequestID: requestID,
		}, map[string]string{"Accept": "text/event-stream", "X-Request-ID": requestID})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Contains(t, strings.ToLower(response.Header().Get("Content-Type")), "text/event-stream")
		events := parseBankAnswerStream(t, response.Body.Bytes(), requestID)
		require.GreaterOrEqual(t, len(events), 4)
		require.Equal(t, bankspace.AgentDeliveryProgress, events[0].Kind)
		require.Equal(t, bankspace.AgentDeliveryFinal, events[len(events)-1].Kind)
		require.NotNil(t, events[len(events)-1].Answer)

		governanceAt, firstSegmentAt := -1, -1
		for position, event := range events {
			switch event.Kind {
			case bankspace.AgentDeliveryGovernance:
				require.NotNil(t, event.Answer)
				require.Empty(t, event.Answer.GeneratedAnswer)
				require.Empty(t, event.Answer.Citations)
				governanceAt = position
			case bankspace.AgentDeliverySegment:
				require.NotNil(t, event.Answer)
				require.NotEmpty(t, event.Answer.GeneratedAnswer)
				if firstSegmentAt < 0 {
					firstSegmentAt = position
				}
			}
		}
		require.GreaterOrEqual(t, governanceAt, 0)
		require.Greater(t, firstSegmentAt, governanceAt)

		streamAnswer := *events[len(events)-1].Answer
		require.Equal(t, requestID, streamAnswer.ID)
		require.Equal(t, jsonAnswer.Question, streamAnswer.Question)
		require.Equal(t, jsonAnswer.Scope, streamAnswer.Scope)
		require.Equal(t, jsonAnswer.Outcome, streamAnswer.Outcome)
		require.Equal(t, jsonAnswer.Partial, streamAnswer.Partial)
		require.Equal(t, jsonAnswer.Degraded, streamAnswer.Degraded)
		jsonDocuments := append([]bankspace.AnswerDocument(nil), jsonAnswer.Documents...)
		streamDocuments := append([]bankspace.AnswerDocument(nil), streamAnswer.Documents...)
		require.Len(t, streamDocuments, len(jsonDocuments))
		for position := range jsonDocuments {
			require.True(t, jsonDocuments[position].UpdatedAt.Equal(streamDocuments[position].UpdatedAt))
			jsonDocuments[position].UpdatedAt = time.Time{}
			streamDocuments[position].UpdatedAt = time.Time{}
		}
		require.Equal(t, jsonDocuments, streamDocuments)
		require.Equal(t, jsonAnswer.Citations, streamAnswer.Citations)
		require.Equal(t, jsonAnswer.GeneratedAnswer, streamAnswer.GeneratedAnswer)
		require.Equal(t, jsonAnswer.Parts, streamAnswer.Parts)
		require.Equal(t, jsonAnswer.RerankOutcome, streamAnswer.RerankOutcome)
		require.Equal(t, jsonAnswer.Watermarked, streamAnswer.Watermarked)
		require.Equal(t, jsonAnswer.Classification, streamAnswer.Classification)
		require.Equal(t, jsonAnswer.PrintRestricted, streamAnswer.PrintRestricted)

		deliveries, err := bankspace.AgentDeliveries(fixture.db, owner, requestID)
		require.NoError(t, err)
		require.Len(t, deliveries, len(events))
		for position, delivery := range deliveries {
			require.Equal(t, position+1, delivery.Seq)
			require.Equal(t, events[position].Kind, delivery.Kind)
		}
		require.Contains(t, string(fixture.request(t, owner, answersPath, nil, http.StatusOK)), requestID)

		options, ok := models.chat.lastOptions()
		require.True(t, ok)
		require.True(t, options.TemperatureSet)
		require.InDelta(t, 0.35, options.Temperature, 1e-6)
		require.InDelta(t, 0.88, options.TopP, 1e-6)
		require.Equal(t, 512, options.MaxTokens)
		sawTools := false
		for _, call := range models.chat.optionsSnapshot() {
			sawTools = sawTools || len(call.Tools) > 0
		}
		require.True(t, sawTools)
		require.GreaterOrEqual(t, models.chat.streamCount(), 4)
	})
}

func TestBankAnswerFailures(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		models := newEvalModels()
		index, _ := answerEngineWithModels(t, fixture, models, syntheticRerankModelID)
		fixture.vectorOnly = false
		owner := fixture.user(t, "owner", false)
		lib := fixture.library(t, owner, "合成指引")
		doc := fixture.document(t, lib, "档案外借", types.DocumentControl{})
		indexEvidence(t, fixture, index, doc, "档案外借应提前两天登记。")
		require.NotNil(t, fixture.chunks)
		ctx := fixture.requestContext(t, owner)
		scope, err := fixture.space.NewWebToolScope(ctx, owner, "all")
		require.NoError(t, err)
		tool := bankspace.NewToolSession(scope, fixture.chunks)

		index.failKeyword = true
		degraded := tool.Run(ctx, bankspace.ToolActionSearchKnowledge, `{"query":"档案外借多久？"}`)
		require.Equal(t, "ok", degraded.Status)
		require.NotEmpty(t, degraded.Items)
		require.Len(t, degraded.Modes, 1)
		require.Equal(t, bankspace.ToolModeSemantic, degraded.Modes[0].ModeUsed)
		require.True(t, degraded.Modes[0].Degraded)
		require.Contains(t, degraded.Modes[0].FallbackReason, "hybrid_channel_unavailable")

		answer := submitQuestion(t, fixture, owner, "档案外借多久？", "all")
		require.Equal(t, "answer", answer.Outcome)
		require.False(t, answer.Partial)
		require.Len(t, answer.Citations, 1)
		require.Contains(t, answer.Citations[0].Sentence, "提前两天")
		foundDegradedAttempt := false
		for _, attempt := range bankToolAttempts(t, fixture, answer.ID) {
			if attempt.Tool != bankspace.ToolActionSearchKnowledge {
				continue
			}
			for _, mode := range bankDecodeAttemptDetail(t, attempt.Detail).ActualModes {
				if mode.ModeUsed == bankspace.ToolModeSemantic && mode.Degraded {
					foundDegradedAttempt = true
				}
			}
		}
		require.True(t, foundDegradedAttempt)

		models.chat.setAvailable(false)
		missingModel := fixture.request(t, owner, answersPath,
			bankspace.Question{Query: "档案外借多久？", Scope: "all"}, http.StatusServiceUnavailable)
		require.NotContains(t, string(missingModel), "提前两天")
		models.chat.setAvailable(true)

		require.NoError(t, fixture.db.Table("bank_retrieval").Where("id=1").
			Updates(map[string]any{"mode": "keyword", "rerank": false, "top_k": 10, "recall": 10}).Error)
		outage := tool.Run(ctx, bankspace.ToolActionSearchKnowledge, `{"query":"档案外借多久？"}`)
		require.Equal(t, "dependency_unavailable", outage.Status)
		outageRaw := fixture.request(t, owner, answersPath,
			bankspace.Question{Query: "档案外借多久？", Scope: "all"}, http.StatusOK)
		require.NotContains(t, string(outageRaw), "提前两天")
		var outageReply struct{ Data bankspace.Answer }
		require.NoError(t, json.Unmarshal(outageRaw, &outageReply))
		require.Equal(t, "unavailable", outageReply.Data.Outcome)
		require.True(t, outageReply.Data.Partial)
		require.Empty(t, outageReply.Data.Citations)
		require.Empty(t, outageReply.Data.Documents)

		index.failKeyword = false
		require.NoError(t, fixture.db.Table("bank_retrieval").Where("id=1").
			Updates(map[string]any{"mode": "hybrid", "rerank": true, "top_k": 10, "recall": 10}).Error)
		var successfulBefore, failedBefore int64
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).
			Where("action = ? AND outcome = ?", "bank.answer", types.AuditOutcomeSuccess).Count(&successfulBefore).Error)
		require.EqualValues(t, 1, successfulBefore)
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).
			Where("action = ? AND outcome = ?", "bank.answer", types.AuditOutcomeFailed).Count(&failedBefore).Error)
		require.NoError(t, fixture.db.Exec("DROP TABLE bank_answer_audits").Error)
		result := fixture.request(t, owner, answersPath,
			bankspace.Question{Query: "档案外借多久？", Scope: "all"}, http.StatusServiceUnavailable)
		require.NotContains(t, string(result), "提前两天")
		var successfulAfter, failedAfter int64
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).
			Where("action = ? AND outcome = ?", "bank.answer", types.AuditOutcomeSuccess).Count(&successfulAfter).Error)
		require.Equal(t, successfulBefore, successfulAfter)
		require.NoError(t, fixture.db.Model(&types.AuditLog{}).
			Where("action = ? AND outcome = ?", "bank.answer", types.AuditOutcomeFailed).Count(&failedAfter).Error)
		require.Greater(t, failedAfter, failedBefore)
	})
}
