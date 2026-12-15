package bankspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/cohererank"
	"github.com/Tencent/WeKnora/internal/models/api/openaicompletions"
	"github.com/Tencent/WeKnora/internal/models/api/openaiembeddings"
	"github.com/Tencent/WeKnora/internal/models/api/openairesponses"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

const (
	candidateChatPath       = "/chat/completions"
	candidateResponsesPath  = "/responses"
	candidateEmbeddingsPath = "/embeddings"
	candidateRerankPath     = "/rerank"
)

type modelCandidate struct {
	discoveryInput
	Provider           string                 `json:"provider"`
	Name               string                 `json:"name"`
	Type               types.ModelType        `json:"type"`
	TargetURL          string                 `json:"target_url"`
	internalParameters *types.ModelParameters `json:"-"`
}

type candidateResult struct {
	OK        bool   `json:"ok"`
	Dimension int    `json:"dimension,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func (s *Service) checkModelCandidate(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if s.search == nil || s.search.audit == nil {
		fail(c, ErrUnavailable)
		return
	}
	started := time.Now()
	var input modelCandidate
	var result candidateResult
	var rejection string
	purpose := "unknown"
	if !decodeDiscoveryInput(c, &input, 12<<10) {
		rejection = "请求格式错误或内容过大"
	} else {
		switch input.Type {
		case types.ModelTypeKnowledgeQA, types.ModelTypeEmbedding, types.ModelTypeRerank, types.ModelTypeVLLM:
			purpose = string(input.Type)
			result, rejection = probeModelCandidate(c.Request.Context(), input)
		default:
			rejection = "请选择文本、向量、重排或视觉用途"
		}
	}
	latencyMS := time.Since(started).Milliseconds()
	status := http.StatusOK
	if rejection != "" {
		status = http.StatusBadRequest
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
	defer cancel()
	err := s.policyAudit(ctx, s.db.WithContext(ctx), actorOf(c), "bank.model.candidate.check", "candidate",
		map[string]any{"ok": result.OK, "status": status, "purpose": purpose, "latency_ms": latencyMS})
	if err != nil {
		fail(c, ErrUnavailable)
		return
	}
	if rejection != "" {
		c.AbortWithStatusJSON(status, gin.H{"success": false, "message": rejection})
		return
	}
	ok(c, result)
}

func probeModelCandidate(ctx context.Context, input modelCandidate) (candidateResult, string) {
	if message := input.validate(); message != "" {
		return candidateResult{}, message
	}
	if !validDiscoveryModelID(input.Name, strings.ToLower(input.APIKey)) {
		return candidateResult{}, "请填写有效的模型 ID"
	}
	switch input.Provider {
	case providers.GenericID, providers.OpenaiID, providers.DeepseekID, providers.OpenrouterID, providers.SiliconflowID, providers.ZhipuID:
	default:
		return candidateResult{}, "暂不支持该服务商的保存前检测"
	}
	resolved, rejection := candidateResolve(input.BaseURL, input.Provider, input.Name, input.Type, input.internalParameters)
	if rejection != "" {
		return candidateResult{}, rejection
	}
	requestPath := candidatePath(resolved, input.Type)
	if requestPath == "" {
		return candidateResult{}, "暂不支持该模型的检测协议"
	}
	target := input.BaseURL + requestPath
	if resolved.BaseURL != input.BaseURL {
		return candidateResult{}, "检测地址与获批前缀或模型用途不匹配"
	}
	if input.internalParameters == nil {
		if input.TargetURL != target || resolved.RemoteModel != input.Name {
			return candidateResult{}, "检测地址与获批前缀或模型用途不匹配"
		}
	}
	var headers, extra map[string]string
	if input.internalParameters != nil {
		headers = input.internalParameters.CustomHeaders
		extra = input.internalParameters.ExtraConfig
	}
	endpoint, err := resolved.Endpoint(input.Type, modelruntime.Connection{
		Credentials: api.Credentials{APIKey: input.APIKey},
		Headers:     headers,
		Extra:       extra,
		Client:      discoveryHTTPClient(target),
	})
	if err != nil || endpoint.Resolve(requestPath) != target {
		return candidateResult{}, "服务商实际请求地址与确认地址不一致"
	}
	if input.internalParameters == nil {
		endpoint.Headers = nil
	}
	if input.internalParameters == nil && input.Type == types.ModelTypeEmbedding {
		resolved.Embeddings.ExtraBody = nil
	}
	body, err := candidateBody(resolved, endpoint, requestPath, input.Type)
	if err != nil {
		return candidateResult{}, "无法构造该模型的检测请求"
	}
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	request, _, err := endpoint.NewRequest(ctx, target, body, false)
	if err != nil {
		return candidateResult{Reason: "无法创建请求，请检查出站访问策略"}, ""
	}
	request.Header.Del("X-Conversation-ID")
	request.Header.Set("Accept", "application/json")
	response, err := endpoint.Do(request)
	if err != nil {
		return candidateFailure(err), ""
	}
	defer response.Body.Close()
	raw, err := api.ReadResponseCapped(response.Body, discoveryBodyMax)
	if err != nil {
		return candidateFailure(err), ""
	}
	return validateCandidateResponse(requestPath, raw), ""
}

func candidateResolve(
	base, provider, name string, kind types.ModelType, params *types.ModelParameters,
) (*modelruntime.Resolved, string) {
	if params != nil && kind != types.ModelTypeEmbedding {
		return nil, "内部候选配置仅支持向量模型"
	}
	ref := modelruntime.Ref{Provider: provider, Model: name, ModelType: kind, BaseURL: base}
	if params != nil {
		ref.Extra = params.ExtraConfig
		ref.Override = params.Spec
		ref.TruncatePromptTokens = params.EmbeddingParameters.TruncatePromptTokens
	}
	resolved, err := modelruntime.Resolve(ref)
	if err != nil || resolved.Vendor.ID != provider || !resolved.Vendor.SupportsType(kind) {
		return nil, "服务商不支持该模型用途"
	}
	if params == nil {
		return resolved, ""
	}
	if resolved.EmbeddingAPI != api.EmbeddingOpenAI {
		return nil, "暂不支持该模型的检测协议"
	}
	if candidateHasDimensionOverride(resolved.Embeddings) {
		return nil, "向量模型包含维度覆盖设置"
	}
	return resolved, ""
}

func candidateHasDimensionOverride(settings api.EmbeddingsSettings) bool {
	field := strings.TrimSpace(settings.DimensionsField)
	for key := range settings.ExtraBody {
		normalized := strings.ToLower(strings.TrimSpace(key))
		switch normalized {
		case "dimensions", "dimension", "outputdimensionality", "output_dimensionality":
			return true
		}
		if field != "" && strings.EqualFold(normalized, field) {
			return true
		}
	}
	return false
}

func candidatePath(resolved *modelruntime.Resolved, kind types.ModelType) string {
	protocol := resolved.Vendor.API
	if kind == types.ModelTypeKnowledgeQA || kind == types.ModelTypeVLLM {
		protocol = resolved.API
	}
	if resolved.Vendor.AuthStyleFor(protocol) != providers.AuthBearer {
		return ""
	}
	switch kind {
	case types.ModelTypeKnowledgeQA, types.ModelTypeVLLM:
		if protocol == api.APIOpenAICompletions {
			return candidateChatPath
		}
		if protocol == api.APIOpenAIResponses && resolved.Vendor.ID == providers.OpenaiID {
			return candidateResponsesPath
		}
	case types.ModelTypeEmbedding:
		if resolved.EmbeddingAPI == api.EmbeddingOpenAI && !strings.HasSuffix(resolved.BaseURL, candidateEmbeddingsPath) &&
			(resolved.Embeddings.Path == "" || resolved.Embeddings.Path == candidateEmbeddingsPath) {
			return candidateEmbeddingsPath
		}
	case types.ModelTypeRerank:
		if resolved.RerankAPI == api.RerankCohere && !strings.HasSuffix(resolved.BaseURL, candidateRerankPath) &&
			(resolved.Rerank.Path == "" || resolved.Rerank.Path == candidateRerankPath) {
			return candidateRerankPath
		}
	}
	return ""
}

var candidateDocuments = []string{"天空是蓝色的。", "草地是绿色的。"}

func candidateBody(
	resolved *modelruntime.Resolved, endpoint api.Endpoint, path string, kind types.ModelType,
) (map[string]any, error) {
	messages := []api.Message{{Role: "user", Content: "请只回复 OK。"}}
	maxTokens := 64
	if kind == types.ModelTypeVLLM {
		messages = []api.Message{visionProbeMessage()}
		maxTokens = visionProbeMaxTokens
	}
	options := &api.Options{MaxTokens: maxTokens, Isolated: true}
	switch path {
	case candidateChatPath:
		settings := resolved.OpenAICompletions
		settings.ExtraBody = nil
		client := openaicompletions.New(openaicompletions.Config{
			Endpoint: endpoint, Settings: settings, ThinkingLevels: resolved.ThinkingLevels, Reasoning: resolved.Spec.Reasoning,
		})
		return client.BuildRequestBody(messages, options, false)
	case candidateResponsesPath:
		settings := resolved.OpenAIResponses
		settings.ExtraBody = nil
		client := openairesponses.New(openairesponses.Config{
			Endpoint: endpoint, Settings: settings, ThinkingLevels: resolved.ThinkingLevels, Reasoning: resolved.Spec.Reasoning,
		})
		return client.BuildRequestBody(messages, options, false)
	case candidateEmbeddingsPath:
		settings := resolved.Embeddings
		client := openaiembeddings.New(openaiembeddings.Config{Endpoint: endpoint, Settings: settings})
		if settings.TextAsMessages {
			return client.BuildTextMessageBody("蓝色的天空", api.EmbedDocument), nil
		}
		return client.BuildRequestBody([]string{"蓝色的天空"}, api.EmbedDocument), nil
	case candidateRerankPath:
		settings := resolved.Rerank
		settings.ExtraBody = nil
		client := cohererank.New(cohererank.Config{Endpoint: endpoint, Settings: settings})
		return client.BuildRequestBody("天空是什么颜色？", candidateDocuments)
	}
	return nil, ErrInvalid
}

func candidateFailure(err error) candidateResult {
	var upstream *api.HTTPError
	switch {
	case errors.As(err, &upstream):
		reason := fmt.Sprintf("上游返回 HTTP %d", upstream.StatusCode)
		switch upstream.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			reason += "，请核对密钥和模型权限"
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			reason += "，请核对模型和接口地址"
		case http.StatusTooManyRequests:
			reason += "，请稍后重试"
		default:
			if upstream.StatusCode >= 300 && upstream.StatusCode < 400 {
				reason += "，已拒绝重定向"
			}
		}
		return candidateResult{Reason: reason}
	case errors.Is(err, api.ErrResponseTooLarge):
		return candidateResult{Reason: "上游响应过大"}
	case errors.Is(err, context.DeadlineExceeded):
		return candidateResult{Reason: "上游检测超时"}
	case errors.Is(err, context.Canceled):
		return candidateResult{Reason: "检测已取消"}
	default:
		return candidateResult{Reason: "无法连接上游，请检查网络、证书和出站策略"}
	}
}

func validateCandidateResponse(path string, raw []byte) candidateResult {
	invalid := candidateResult{Reason: "上游响应格式无效"}
	raw = bytes.TrimSpace(raw)
	if path == candidateRerankPath && len(raw) > 0 && raw[0] == '[' {
		return validateCandidateRanking(raw)
	}
	var reply struct {
		Error   *json.RawMessage `json:"error"`
		Status  string           `json:"status"`
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Output []struct {
			Type    string          `json:"type"`
			Content json.RawMessage `json:"content"`
		} `json:"output"`
		Data []struct {
			Index     *int       `json:"index"`
			Embedding []*float32 `json:"embedding"`
		} `json:"data"`
		Results json.RawMessage `json:"results"`
	}
	if json.Unmarshal(raw, &reply) != nil {
		return invalid
	}
	if reply.Error != nil || reply.Status == "failed" {
		return candidateResult{Reason: "上游报告模型调用失败"}
	}
	switch path {
	case candidateChatPath:
		if len(reply.Choices) > 0 && candidateHasText(reply.Choices[0].Message.Content, "text") {
			return candidateResult{OK: true}
		}
	case candidateResponsesPath:
		for _, item := range reply.Output {
			if item.Type == "message" && candidateHasText(item.Content, "output_text") {
				return candidateResult{OK: true}
			}
		}
	case candidateEmbeddingsPath:
		if len(reply.Data) != 1 || len(reply.Data[0].Embedding) == 0 || reply.Data[0].Index != nil && *reply.Data[0].Index != 0 {
			return invalid
		}
		for _, value := range reply.Data[0].Embedding {
			if value == nil || math.IsInf(float64(*value), 0) || math.IsNaN(float64(*value)) {
				return candidateResult{Reason: "上游向量数值无效"}
			}
		}
		return candidateResult{OK: true, Dimension: len(reply.Data[0].Embedding)}
	case candidateRerankPath:
		return validateCandidateRanking(reply.Results)
	}
	return invalid
}

func candidateHasText(content json.RawMessage, kind string) bool {
	var text string
	if kind == "text" && json.Unmarshal(content, &text) == nil {
		return strings.TrimSpace(text) != ""
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) == nil {
		for _, part := range parts {
			if part.Type == kind && strings.TrimSpace(part.Text) != "" {
				return true
			}
		}
	}
	return false
}

func validateCandidateRanking(raw []byte) candidateResult {
	var results []struct {
		Index          *int     `json:"index"`
		RelevanceScore *float64 `json:"relevance_score"`
		Score          *float64 `json:"score"`
	}
	if json.Unmarshal(raw, &results) != nil || len(results) == 0 {
		return candidateResult{Reason: "上游重排响应格式无效"}
	}
	seen := make([]bool, len(candidateDocuments))
	for _, item := range results {
		if item.Index == nil || *item.Index < 0 || *item.Index >= len(seen) || seen[*item.Index] {
			return candidateResult{Reason: "上游重排索引无效"}
		}
		seen[*item.Index] = true
		if item.RelevanceScore == nil && item.Score == nil {
			return candidateResult{Reason: "上游重排分数无效"}
		}
	}
	return candidateResult{OK: true}
}
