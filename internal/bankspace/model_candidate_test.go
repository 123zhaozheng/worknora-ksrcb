package bankspace

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func candidateRequest(ctx context.Context, service *Service, actor Actor, payload string) *httptest.ResponseRecorder {
	router := gin.New()
	service.registerModelDiscovery(router.Group("", func(c *gin.Context) { c.Set(actorKey, actor) }))
	ctx = context.WithValue(ctx, types.SessionIDContextKey, "private-session")
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/admin/model-candidate-check", strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer session-token")
	request.Header.Set("Cookie", "test=session-cookie")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func candidatePayload(base, provider, kind, path string) string {
	return fmt.Sprintf(`{"base_url":%q,"models_url":%q,"api_key":"fresh-token","provider":%q,"name":"vendor/model-1","type":%q,"target_url":%q}`,
		base, base+"/models", provider, kind, base+path)
}

func requireCandidateAudit(test *testing.T, event types.AuditLog, passed bool, status int) (string, int64) {
	test.Helper()
	var details struct {
		Purpose   string `json:"purpose"`
		LatencyMS int64  `json:"latency_ms"`
	}
	require.NoError(test, json.Unmarshal(event.Details, &details))
	require.Contains(test, []string{"KnowledgeQA", "Embedding", "Rerank", "VLLM", "unknown"}, details.Purpose)
	require.GreaterOrEqual(test, details.LatencyMS, int64(0))
	require.JSONEq(test, fmt.Sprintf(`{"ok":%t,"status":%d,"purpose":%q,"latency_ms":%d}`,
		passed, status, details.Purpose, details.LatencyMS), string(event.Details))
	return details.Purpose, details.LatencyMS
}

func TestBankModelCandidateRejectsUnapprovedInput(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	staff := fixture.user("candidate-staff", false)
	dept := fixture.dept("技术部", staff)
	fixture.admins(dept, staff)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	ctx := context.Background()
	base, other := server.URL+"/v1", server.URL+"/other"
	configureDiscovery(test, base+","+other+","+server.URL+"/anthropic,"+server.URL+"/embeddings", "127.0.0.1")
	body := candidatePayload(base, "generic", "KnowledgeQA", "/chat/completions")
	for _, actor := range []Actor{staff, {UserID: admin.UserID, TenantID: staff.TenantID}, {}} {
		response := candidateRequest(ctx, fixture.svc, actor, body)
		require.Equal(test, http.StatusForbidden, response.Code)
	}
	bad := []string{
		candidatePayload("http://203.0.113.5/v1", "generic", "KnowledgeQA", "/chat/completions"),
		strings.Replace(body, base+"/models", other+"/models", 1),
		strings.Replace(body, base+"/chat", other+"/chat", 1),
		strings.Replace(body, base+"/chat", "https://unapproved.invalid/chat", 1),
		body + `{}`, body + strings.Repeat(" ", 12<<10),
		strings.TrimSuffix(body, "}") + `,"model_id":"check-target"}`,
		strings.TrimSuffix(body, "}") + `,"prompt":"private-question"}`,
		strings.TrimSuffix(body, "}") + `,"extra_config":{"api":"openai-responses"}}`,
		strings.Replace(body, "fresh-token", "", 1),
		strings.Replace(body, "fresh-token", `bad\nheader`, 1),
		strings.Replace(body, "vendor/model-1", "fresh-token", 1),
		strings.Replace(body, "vendor/model-1", "bad/../name", 1),
		candidatePayload(base, "generic", "KnowledgeQA", "/chat/completions?key=fresh-token"),
		candidatePayload(base, "generic", "KnowledgeQA", "/responses"),
		candidatePayload(base, "openai", "KnowledgeQA", "/responses"),
		candidatePayload(base, "generic", "Embedding", "/rerank"),
		candidatePayload(base, "generic", "Rerank", "/embeddings"),
		candidatePayload(base, "generic", "ASR", "/chat/completions"),
		candidatePayload(base, "generic", "", "/chat/completions"),
		candidatePayload(base, "unknown", "KnowledgeQA", "/chat/completions"),
		candidatePayload(base, "azure_openai", "KnowledgeQA", "/chat/completions"),
		candidatePayload(base, "deepseek", "Embedding", "/embeddings"),
		candidatePayload(base, "openai", "Rerank", "/rerank"),
		candidatePayload(server.URL+"/anthropic", "zhipu", "KnowledgeQA", "/chat/completions"),
		candidatePayload(server.URL+"/embeddings", "generic", "Embedding", "/embeddings"),
		candidatePayload(base, "generic", "fresh-token", "/chat/completions"),
	}
	for index, payload := range bad {
		response := candidateRequest(ctx, fixture.svc, admin, payload)
		require.Equal(test, http.StatusBadRequest, response.Code, "case %d", index)
		require.NotContains(test, response.Body.String(), "fresh-token")
		require.NotContains(test, response.Body.String(), server.URL)
		require.NotContains(test, response.Body.String(), `"data"`)
	}
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", other)
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "true")
	require.Equal(test, http.StatusBadRequest, candidateRequest(ctx, fixture.svc, admin, body).Code)
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "")
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", base)
	utils.SetSSRFWhitelistFromRaw("")
	require.Equal(test, http.StatusBadRequest, candidateRequest(ctx, fixture.svc, admin, body).Code)
	require.Zero(test, calls.Load())
	require.Zero(test, models.lookups)
	var events []types.AuditLog
	require.NoError(test, fixture.db.Order("id").Find(&events).Error)
	require.Len(test, events, len(bad)+2)
	for index, event := range events {
		require.Equal(test, types.AuditOutcomeFailed, event.Outcome)
		purpose, _ := requireCandidateAudit(test, event, false, http.StatusBadRequest)
		if index == len(bad)-1 {
			require.Equal(test, "unknown", purpose)
		} else if index >= len(bad) {
			require.Equal(test, "KnowledgeQA", purpose)
		}
	}
}

func TestBankModelCandidateSyntheticChecks(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		assert.Equal(test, http.MethodPost, request.Method)
		assert.Equal(test, "Bearer fresh-token", request.Header.Get("Authorization"))
		assert.Equal(test, "application/json", request.Header.Get("Content-Type"))
		for _, header := range []string{"Cookie", "X-API-Key", "X-Conversation-ID", "Session-ID"} {
			assert.Empty(test, request.Header.Get(header))
		}
		raw, err := io.ReadAll(request.Body)
		assert.NoError(test, err)
		for _, secret := range []string{"fresh-token", "private-key", "session-token", "private-session", "private-model"} {
			assert.NotContains(test, string(raw), secret)
		}
		var body map[string]any
		assert.NoError(test, json.Unmarshal(raw, &body))
		assert.Equal(test, "vendor/model-1", body["model"])
		for _, field := range []string{"tools", "stream", "dimensions", "prompt_cache_key", "previous_response_id"} {
			assert.NotContains(test, body, field)
		}
		switch request.RequestURI {
		case "/proxy/v1/chat/completions":
			assert.Equal(test, []any{map[string]any{"role": "user", "content": "请只回复 OK。"}}, body["messages"])
			assert.True(test, body["max_tokens"] == float64(64) || body["max_completion_tokens"] == float64(64))
			io.WriteString(writer, `{"choices":[{"message":{"content":"OK private-response"}}]}`)
		case "/proxy/v1/embeddings":
			assert.Equal(test, []any{"蓝色的天空"}, body["input"])
			io.WriteString(writer, `{"data":[{"index":0,"embedding":[0.1,0,-0.1,0.7]}]}`)
		case "/proxy/v1/rerank":
			assert.Equal(test, "天空是什么颜色？", body["query"])
			assert.Equal(test, []any{"天空是蓝色的。", "草地是绿色的。"}, body["documents"])
			io.WriteString(writer, `{"results":[{"index":1,"score":0.1},{"index":0,"relevance_score":0.9}]}`)
		default:
			test.Errorf("unexpected endpoint %s", request.RequestURI)
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	base := server.URL + "/proxy/v1"
	configureDiscovery(test, base, "127.0.0.1")
	cases := []struct{ provider, kind, path string }{
		{"generic", "KnowledgeQA", "/chat/completions"},
		{"generic", "Embedding", "/embeddings"},
		{"generic", "Rerank", "/rerank"},
		{"openai", "KnowledgeQA", "/chat/completions"},
		{"openai", "Embedding", "/embeddings"},
		{"deepseek", "KnowledgeQA", "/chat/completions"},
		{"openrouter", "Rerank", "/rerank"},
		{"siliconflow", "Embedding", "/embeddings"},
		{"zhipu", "Rerank", "/rerank"},
	}
	for _, item := range cases {
		body := candidatePayload(base, item.provider, item.kind, item.path)
		response := candidateRequest(context.Background(), fixture.svc, admin, body)
		require.Equal(test, http.StatusOK, response.Code, item)
		require.Contains(test, response.Header().Get("Cache-Control"), "no-store")
		expected := `{"success":true,"data":{"ok":true}}`
		if item.kind == "Embedding" {
			expected = `{"success":true,"data":{"ok":true,"dimension":4}}`
		}
		require.JSONEq(test, expected, response.Body.String(), item)
	}
	require.EqualValues(test, len(cases), calls.Load())
	require.Zero(test, models.lookups)
	var count int64
	require.NoError(test, fixture.db.Model(&types.Model{}).Count(&count).Error)
	require.EqualValues(test, 1, count)
	require.NoError(test, fixture.db.Model(&modelCheck{}).Count(&count).Error)
	require.Zero(test, count)
	var events []types.AuditLog
	require.NoError(test, fixture.db.Order("id").Find(&events).Error)
	require.Len(test, events, len(cases))
	for index, event := range events {
		require.Equal(test, types.AuditAction("bank.model.candidate.check"), event.Action)
		require.Equal(test, "candidate", event.TargetID)
		require.Equal(test, admin.UserID, event.ActorUserID)
		require.Equal(test, types.AuditOutcomeSuccess, event.Outcome)
		purpose, _ := requireCandidateAudit(test, event, true, http.StatusOK)
		require.Equal(test, cases[index].kind, purpose)
	}
}

func TestBankModelCandidateResponsesProtocol(test *testing.T) {
	resolved, err := modelruntime.Resolve(modelruntime.Ref{
		Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "test-model", ModelType: types.ModelTypeKnowledgeQA,
	})
	require.NoError(test, err)
	path := candidatePath(resolved, types.ModelTypeKnowledgeQA)
	require.Equal(test, "/responses", path)
	body, err := candidateBody(resolved, api.Endpoint{Model: "test-model"}, path, types.ModelTypeKnowledgeQA)
	require.NoError(test, err)
	require.Contains(test, body, "input")
	require.NotContains(test, body, "messages")
	require.Equal(test, false, body["store"])
	raw := []byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`)
	require.True(test, validateCandidateResponse(path, raw).OK)
	require.False(test, validateCandidateResponse(path, []byte(`{"choices":[{"message":{"content":"OK"}}]}`)).OK)
	resolved.Embeddings.Path = "/redirect"
	resolved.EmbeddingAPI = api.EmbeddingOpenAI
	require.Empty(test, candidatePath(resolved, types.ModelTypeEmbedding))

	vision, err := modelruntime.Resolve(modelruntime.Ref{
		Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o", ModelType: types.ModelTypeVLLM,
	})
	require.NoError(test, err)
	visionPath := candidatePath(vision, types.ModelTypeVLLM)
	require.Equal(test, "/responses", visionPath)
	visionBody, err := candidateBody(vision, api.Endpoint{Model: "gpt-4o"}, visionPath, types.ModelTypeVLLM)
	require.NoError(test, err)
	visionRaw, err := json.Marshal(visionBody)
	require.NoError(test, err)
	require.Contains(test, visionBody, "input")
	require.NotContains(test, visionBody, "messages")
	requireVisionProbePayload(test, visionRaw)
}

func TestBankModelCandidateVisionProbe(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	cases := []struct {
		name   string
		status int
		reply  string
		passed bool
	}{
		{"success", http.StatusOK, `{"choices":[{"message":{"content":"OK"}}]}`, true},
		{"empty", http.StatusOK, `{"choices":[{"message":{"content":" \n"}}]}`, false},
		{"error", http.StatusOK, `{"error":{"message":"private failure"}}`, false},
		{"rejected", http.StatusBadRequest, `{"error":"image input not supported"}`, false},
	}
	for _, item := range cases {
		test.Run(item.name, func(test *testing.T) {
			var calls int
			var rawBody []byte
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				calls++
				rawBody, _ = io.ReadAll(request.Body)
				writer.WriteHeader(item.status)
				_, _ = io.WriteString(writer, item.reply)
			}))
			base := server.URL + "/v1"
			configureDiscovery(test, base, "127.0.0.1")
			response := candidateRequest(context.Background(), fixture.svc, admin,
				candidatePayload(base, "generic", "VLLM", "/chat/completions"))
			server.Close()
			require.Equal(test, http.StatusOK, response.Code)
			require.Equal(test, 1, calls)
			requireVisionProbePayload(test, rawBody)
			if item.passed {
				require.JSONEq(test, `{"success":true,"data":{"ok":true}}`, response.Body.String())
			} else {
				require.Contains(test, response.Body.String(), `"ok":false`)
				require.NotContains(test, response.Body.String(), "private failure")
			}
		})
	}
	var events []types.AuditLog
	require.NoError(test, fixture.db.Order("id").Find(&events).Error)
	require.Len(test, events, len(cases))
	for index, event := range events {
		purpose, _ := requireCandidateAudit(test, event, cases[index].passed, http.StatusOK)
		require.Equal(test, "VLLM", purpose)
	}
}

func TestBankModelCandidateFailuresAndAudit(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	cases := []struct {
		status                    int
		kind, path, reply, reason string
	}{
		{401, "KnowledgeQA", "/chat/completions", `{"error":"private-response fresh-token"}`, "HTTP 401"},
		{429, "Embedding", "/embeddings", `{"error":"fresh-token"}`, "HTTP 429"},
		{500, "Rerank", "/rerank", `private-response`, "HTTP 500"},
		{307, "KnowledgeQA", "/chat/completions", `private-response`, "重定向"},
		{200, "KnowledgeQA", "/chat/completions", `private-response fresh-token`, "格式"},
		{200, "KnowledgeQA", "/chat/completions", `{"choices":[{"message":{"content":"  "}}]}`, "格式"},
		{200, "KnowledgeQA", "/chat/completions", `{"error":{"message":"private-response fresh-token"}}`, "调用失败"},
		{200, "Embedding", "/embeddings", `{"data":[{"embedding":[1,null]}]}`, "数值"},
		{200, "Embedding", "/embeddings", `{"data":[{"embedding":[1e99]}]}`, "格式"},
		{200, "Embedding", "/embeddings", `{"data":[{"embedding":[]}]}`, "格式"},
		{200, "Embedding", "/embeddings", `{"data":[{"embedding":[1],"index":1}]}`, "格式"},
		{200, "Embedding", "/embeddings", `{"data":[{"embedding":[1]},{"embedding":[2]}]}`, "格式"},
		{200, "Rerank", "/rerank", `{"results":[{"relevance_score":0.1}]}`, "索引"},
		{200, "Rerank", "/rerank", `{"results":[{"index":2,"score":1}]}`, "索引"},
		{200, "Rerank", "/rerank", `[{"index":-1,"score":0}]`, "索引"},
		{200, "Rerank", "/rerank", `[{"index":0,"score":1},{"index":0,"score":0}]`, "索引"},
		{200, "Rerank", "/rerank", `{"results":[{"index":0}]}`, "分数"},
		{200, "Rerank", "/rerank", `{"results":[]}`, "格式"},
		{200, "Rerank", "/rerank", strings.Repeat(" ", discoveryBodyMax+1), "过大"},
	}
	for index, item := range cases {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			calls.Add(1)
			if item.status == http.StatusTemporaryRedirect {
				writer.Header().Set("Location", "/private-response")
			}
			writer.WriteHeader(item.status)
			io.WriteString(writer, item.reply)
		}))
		base := server.URL + "/v1"
		configureDiscovery(test, base, "127.0.0.1")
		body := candidatePayload(base, "generic", item.kind, item.path)
		response := candidateRequest(context.Background(), fixture.svc, admin, body)
		server.Close()
		require.EqualValues(test, 1, calls.Load(), index)
		require.Equal(test, http.StatusOK, response.Code, index)
		require.Contains(test, response.Body.String(), item.reason, index)
		require.Contains(test, response.Body.String(), `"success":true`)
		require.Contains(test, response.Body.String(), `"ok":false`)
		for _, secret := range []string{"fresh-token", "private-response", server.URL, "vendor/model-1", "dimension"} {
			require.NotContains(test, response.Body.String(), secret)
		}
	}
	require.Zero(test, models.lookups)
	var events []types.AuditLog
	require.NoError(test, fixture.db.Order("id").Find(&events).Error)
	require.Len(test, events, len(cases))
	for index, event := range events {
		require.Equal(test, types.AuditOutcomeFailed, event.Outcome)
		purpose, _ := requireCandidateAudit(test, event, false, http.StatusOK)
		require.Equal(test, cases[index].kind, purpose)
	}
}

func TestBankModelCandidateTimeoutAndMissingAudit(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if calls.Add(1) == 1 {
			io.Copy(io.Discard, request.Body)
			writer.WriteHeader(http.StatusOK)
			writer.(http.Flusher).Flush()
			<-request.Context().Done()
			return
		}
		io.WriteString(writer, `{"data":[{"embedding":[1,2]}]}`)
	}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(test, base, "127.0.0.1")
	body := candidatePayload(base, "generic", "Embedding", "/embeddings")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	response := candidateRequest(ctx, fixture.svc, admin, body)
	require.Equal(test, http.StatusOK, response.Code)
	require.Contains(test, response.Body.String(), "超时")
	var event types.AuditLog
	require.NoError(test, fixture.db.Take(&event).Error)
	require.Equal(test, types.AuditOutcomeFailed, event.Outcome)
	purpose, latencyMS := requireCandidateAudit(test, event, false, http.StatusOK)
	require.Equal(test, "Embedding", purpose)
	require.Positive(test, latencyMS)
	require.NoError(test, fixture.db.Migrator().DropTable(&types.AuditLog{}))
	response = candidateRequest(context.Background(), fixture.svc, admin, body)
	require.Equal(test, http.StatusServiceUnavailable, response.Code)
	require.NotContains(test, response.Body.String(), "dimension")
	fixture.svc.search = nil
	response = candidateRequest(context.Background(), fixture.svc, admin, body)
	require.Equal(test, http.StatusServiceUnavailable, response.Code)
	require.EqualValues(test, 2, calls.Load())
}
