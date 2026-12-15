package bankspace

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/openaicompletions"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
)

func answerGenerationSample() Answer {
	return Answer{
		ID: "answer-id", Question: "青禾经营贷年化利率是多少？", Scope: "all", Outcome: "answer",
		Documents: []AnswerDocument{{ID: "doc-1", Title: "青禾经营贷"}},
		Citations: []Citation{{DocumentID: "doc-1", ChunkID: "chunk-1", Sentence: "青禾经营贷年化利率为3.1%。"}},
	}
}

func configureGenerationPolicy(t *testing.T, fixture *fixture, model *types.Model, textID string) {
	t.Helper()
	model.IsBuiltin = true
	require.NoError(t, fixture.db.Table("bank_model_policy").Where("id = 1").
		Updates(map[string]any{"revision": 1, "text_id": textID}).Error)
}

func TestBankAnswerGenerationHTTPBody(t *testing.T) {
	utils.SetSSRFWhitelistFromRaw("127.0.0.1")
	t.Cleanup(func() { utils.SetSSRFWhitelistFromRaw("") })
	require.Equal(t, 0.123456789012345, restoreProfileFloat(0.123456789012345))

	for _, testCase := range []struct {
		name        string
		temperature float64
		want        float64
	}{
		{name: "configured temperature from REAL", temperature: float64(float32(0.35)), want: 0.35},
		{name: "explicit zero temperature", temperature: 0, want: 0},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, _, models := newModelCheckFixture(t)
			actor := fixture.user("answer-employee", false)
			configureGenerationPolicy(t, fixture, &models.model, models.model.ID)
			models.model.Parameters.MaxOutputTokens = 400
			temperature, topP := testCase.temperature, float64(float32(0.88))
			require.NoError(t, fixture.db.Create(&modelProfile{
				ModelID: models.model.ID, Temperature: &temperature, TopP: &topP, UpdatedAt: fixture.clock,
			}).Error)

			received := make(chan map[string]any, 1)
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				raw, _ := io.ReadAll(request.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				received <- body
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"根据[1]，青禾经营贷年化利率为3.1%。"},"finish_reason":"stop"}]}`))
			}))
			defer server.Close()
			models.chat = openaicompletions.New(openaicompletions.Config{
				Endpoint: api.Endpoint{
					BaseURL: server.URL + "/v1", Model: "check-chat", ModelID: models.model.ID,
					Auth: api.BearerAuth("test-secret-key"), Client: &http.Client{Transport: &http.Transport{Proxy: nil}},
				},
				Settings: api.DefaultOpenAICompletions(),
			})

			modelCtx, cancel := context.WithTimeout(types.WithExecutionTenant(context.Background(), actor.TenantID), 15*time.Second)
			defer cancel()
			model, err := fixture.svc.answerGenerationModel(modelCtx)
			require.NoError(t, err)
			require.NotNil(t, model)
			profile, err := mcConnectionProfileFor(fixture.db.WithContext(modelCtx), model.ID)
			require.NoError(t, err)
			require.NotNil(t, profile)
			client, err := fixture.svc.models.GetChatModel(modelCtx, model.ID)
			require.NoError(t, err)
			require.NotNil(t, client)

			answer := answerGenerationSample()
			answer.Question = "预留电话13800000000对应的年化利率是多少？"
			answer.Citations[0].Sentence = "青禾经营贷年化利率为3.1%，预留电话13800000000。"
			original := answer.Citations[0]
			masked := maskAnswer(answer)
			require.NotContains(t, masked.Question, "13800000000")
			require.NotContains(t, masked.Citations[0].Sentence, "13800000000")

			messages := []chat.Message{
				{Role: "system", Content: "请只依据编号引用回答。"},
				{
					Role: "user",
					Content: "员工问题：\n" + masked.Question +
						"\n\n编号引用：\n[1] " + masked.Citations[0].Sentence,
				},
			}
			response, err := client.Chat(modelCtx, messages, answerGenerationOptions(model, profile))
			require.NoError(t, err)
			require.Equal(t, "根据[1]，青禾经营贷年化利率为3.1%。", response.Content)
			require.Equal(t, original, answer.Citations[0])

			select {
			case body := <-received:
				messages := body["messages"].([]any)
				require.Len(t, messages, 2)
				user := messages[1].(map[string]any)["content"].(string)
				require.Contains(t, user, "〔已脱敏〕")
				require.NotContains(t, user, "13800000000")
				require.Equal(t, testCase.want, body["temperature"])
				require.Equal(t, 0.88, body["top_p"])
				require.Equal(t, float64(400), body["max_completion_tokens"])
			case <-time.After(time.Second):
				t.Fatal("model request was not sent")
			}
		})
	}
}

func TestBankAnswerGenerationSelectionAndOutputLimit(t *testing.T) {
	t.Run("revision zero uses deployment default", func(t *testing.T) {
		fixture, _, models := newModelCheckFixture(t)
		models.model.IsBuiltin, models.model.IsDefault = true, true
		require.NoError(t, fixture.db.Model(&models.model).Where("id = ?", models.model.ID).
			Updates(map[string]any{"is_builtin": true, "is_default": true}).Error)
		private := types.Model{
			ID: "private-chat", TenantID: models.model.TenantID,
			Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, IsDefault: true,
		}
		require.NoError(t, fixture.db.Create(&private).Error)
		calls := 0
		models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
			calls++
			return &types.ChatResponse{Content: "已选部署默认模型"}, nil
		}}
		actor := fixture.user("answer-employee", false)
		modelCtx := types.WithExecutionTenant(context.Background(), actor.TenantID)
		model, err := fixture.svc.answerGenerationModel(modelCtx)
		require.NoError(t, err)
		require.NotNil(t, model)
		require.Equal(t, models.model.ID, model.ID)
		require.Equal(t, 1, models.lookups)

		client, err := fixture.svc.models.GetChatModel(modelCtx, model.ID)
		require.NoError(t, err)
		require.NotNil(t, client)
		response, err := client.Chat(
			modelCtx,
			[]chat.Message{{Role: "user", Content: "检查默认模型"}},
			answerGenerationOptions(model, nil),
		)
		require.NoError(t, err)
		require.Equal(t, "已选部署默认模型", response.Content)
		require.Equal(t, 1, calls)
	})

	t.Run("token cap respects deployment cap and lower model limit", func(t *testing.T) {
		for _, example := range []struct {
			name        string
			modelLimit  int
			wantMaxToks int
		}{
			{name: "deployment default", modelLimit: 0, wantMaxToks: answerGenerationMaxTokens},
			{name: "lower model limit", modelLimit: 400, wantMaxToks: 400},
			{name: "model limit above deployment cap", modelLimit: answerGenerationMaxTokens + 100, wantMaxToks: answerGenerationMaxTokens},
		} {
			t.Run(example.name, func(t *testing.T) {
				model := &types.Model{Parameters: types.ModelParameters{MaxOutputTokens: example.modelLimit}}
				require.Equal(t, example.wantMaxToks, answerGenerationOptions(model, nil).MaxTokens)
			})
		}

		zero, topP := 0.0, 0.88
		options := answerGenerationOptions(&types.Model{}, &modelProfile{Temperature: &zero, TopP: &topP})
		require.True(t, options.TemperatureSet)
		require.Zero(t, options.Temperature)
		require.Equal(t, 0.88, options.TopP)
	})

	t.Run("explicit empty policy does not fall back", func(t *testing.T) {
		fixture, _, models := newModelCheckFixture(t)
		configureGenerationPolicy(t, fixture, &models.model, "")
		require.NoError(t, fixture.db.Model(&models.model).Where("id = ?", models.model.ID).
			Updates(map[string]any{"is_builtin": true, "is_default": true}).Error)
		calls := 0
		models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
			calls++
			return &types.ChatResponse{Content: "不应回退"}, nil
		}}
		actor := fixture.user("answer-employee", false)
		model, err := fixture.svc.answerGenerationModel(
			types.WithExecutionTenant(context.Background(), actor.TenantID),
		)
		require.NoError(t, err)
		require.Nil(t, model)
		require.Zero(t, calls)
		require.Zero(t, models.lookups)
	})
}

func TestBankAnswerGeneratedAuditAndHistory(t *testing.T) {
	fixture, _, _ := newModelCheckFixture(t)
	ctx := context.Background()
	require.NoError(t, fixture.db.AutoMigrate(&answerAudit{}, &types.Chunk{}))
	owner, reader := fixture.user("owner", false), fixture.user("reader", false)
	kbID := fixture.kb(owner, "制度")
	fixture.grant(kbID, owner, SubjectUser, reader.UserID, LevelRead, false, false)

	const sentence = "办理前联系13800000000，青禾经营贷年化利率为3.1%。"
	document := types.Knowledge{
		ID: "audit-doc", TenantID: owner.TenantID, KnowledgeBaseID: kbID, Title: "制度",
		Type: "file", ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: 2}, CustomMetadata: types.JSON("{}"),
	}
	require.NoError(t, fixture.db.Create(&document).Error)
	var stored types.Knowledge
	require.NoError(t, fixture.db.First(&stored, "id = ?", document.ID).Error)
	chunk := types.Chunk{
		ID: "audit-chunk", TenantID: owner.TenantID, KnowledgeBaseID: kbID, KnowledgeID: document.ID,
		ChunkIndex: 1, StartAt: 10, EndAt: 10 + utf8.RuneCountInString(sentence), Content: sentence,
		ContentRevision: 3, IsEnabled: true, IndexStatus: "ready", ChunkType: types.ChunkTypeText,
	}
	require.NoError(t, fixture.db.Create(&chunk).Error)
	answer := Answer{
		ID: "generated-audit-answer", Question: "电话13800000000对应的利率？", Scope: "all",
		Time: fixture.clock.UTC(), Outcome: "answer",
		Documents: []AnswerDocument{{
			ID: document.ID, KBID: kbID, Title: document.Title, Library: "制度",
			Revision: stored.DocumentRevision, UpdatedAt: stored.UpdatedAt, Readable: true,
		}},
		Citations: []Citation{{
			DocumentID: document.ID, ChunkID: chunk.ID, ChunkIndex: chunk.ChunkIndex,
			Revision: chunk.ContentRevision, Start: chunk.StartAt, End: chunk.EndAt, Sentence: sentence,
		}},
		GeneratedAnswer: "根据[1]，请联系reader@example.com。",
	}
	require.NoError(t, fixture.svc.saveAnswer(ctx, reader, answer))

	var audit answerAudit
	require.NoError(t, fixture.db.Where("request_id = ?", answer.ID).Take(&audit).Error)
	require.Contains(t, audit.Payload, `"generated_answer"`)
	require.Contains(t, audit.Payload, "〔已脱敏〕")
	require.NotContains(t, audit.Payload, "13800000000")
	require.NotContains(t, audit.Payload, "reader@example.com")

	history, err := fixture.svc.answerHistory(ctx, reader, "")
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, maskSensitiveText(answer.GeneratedAnswer), history[0].GeneratedAnswer)
	require.NotContains(t, history[0].Citations[0].Sentence, "13800000000")

	require.NoError(t, fixture.db.Where("kb_id = ? AND subject_id = ?", kbID, reader.UserID).
		Delete(&grantRow{}).Error)
	history, err = fixture.svc.answerHistory(ctx, reader, "")
	require.NoError(t, err)
	require.Empty(t, history)
}
