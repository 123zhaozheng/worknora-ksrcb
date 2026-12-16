package bankspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/handler/dto"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func ioReadAllLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("body too large")
	}
	return data, nil
}

type mcCreateModelItem struct {
	Name            string                      `json:"name"`
	DisplayName     string                      `json:"display_name"`
	Type            types.ModelType             `json:"type"`
	Description     string                      `json:"description"`
	Dimension       int                         `json:"dimension"`
	ContextWindow   int                         `json:"context_window"`
	MaxOutputTokens int                         `json:"max_output_tokens"`
	MaxConcurrency  int                         `json:"max_concurrency"`
	SupportsVision  *bool                       `json:"supports_vision"`
	EmbeddingParams *mcEmbeddingParametersPatch `json:"embedding_parameters"`
	Provider        string                      `json:"provider"`
	BaseURL         string                      `json:"base_url"`
	APIKey          string                      `json:"api_key"`
	Source          types.ModelSource           `json:"source"`
	Parameters      *types.ModelParameters      `json:"parameters"`
}

type mcBatchCreateInput struct {
	APIKey string              `json:"api_key"`
	Models []mcCreateModelItem `json:"models"`
	Items  []mcCreateModelItem `json:"items"`
}

type mcBatchItemResult struct {
	Name        string          `json:"name"`
	Type        types.ModelType `json:"type,omitempty"`
	ModelID     string          `json:"model_id,omitempty"`
	DisplayName string          `json:"display_name,omitempty"`
	OK          bool            `json:"ok"`
	Error       string          `json:"error,omitempty"`
	Retryable   bool            `json:"retryable,omitempty"`
}

type mcBatchCreateResponse struct {
	Results []mcBatchItemResult `json:"results"`
	Created int                 `json:"created"`
	Failed  int                 `json:"failed"`
}

func decodeBatchCreateInput(c *gin.Context, req *mcBatchCreateInput) bool {
	body, err := ioReadAllLimited(c.Request.Body, 256<<10)
	if err != nil {
		return false
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return false
	}
	if trimmed[0] == '[' {
		var items []mcCreateModelItem
		if json.Unmarshal(trimmed, &items) != nil {
			return false
		}
		req.Models = items
		return true
	}
	if json.Unmarshal(trimmed, req) != nil {
		return false
	}
	return len(req.Models) > 0 || len(req.Items) > 0
}

func mcValidModelName(name, key string) bool {
	if name == "" || utf8.RuneCountInString(name) > 100 || !discoveryModelID.MatchString(name) ||
		strings.Contains(name, "//") || path.Clean(name) != name {
		return false
	}
	if key != "" && strings.Contains(strings.ToLower(name), strings.ToLower(key)) {
		return false
	}
	return true
}

func (s *Service) addConnectionModels(ctx context.Context, actor Actor, id string, req mcBatchCreateInput) (*mcBatchCreateResponse, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	if err := s.requireConnectionAudit(); err != nil {
		return nil, err
	}
	if s.models == nil {
		return nil, ErrUnavailable
	}
	if err := s.ensureModelConnections(ctx); err != nil {
		return nil, ErrUnavailable
	}
	conn, err := s.findConnectionForAdmin(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	existing, err := s.connectionModels(ctx, conn.ID)
	if err != nil {
		return nil, err
	}
	if mcConnectionReadOnly(conn, existing) {
		return nil, forbidden("本地连接为只读")
	}
	connBase := mcCanonicalBase(conn.BaseURL)
	items := append(append([]mcCreateModelItem{}, req.Models...), req.Items...)
	if len(items) == 0 {
		return nil, invalid("请选择要保存的模型")
	}
	batchKey := strings.TrimSpace(req.APIKey)
	if batchKey != "" {
		if len(batchKey) > 4096 || !discoveryKey.MatchString(batchKey) {
			return nil, invalid("请填写有效的 API Key")
		}
	} else {
		batchKey = s.connectionStoredKey(conn, existing)
	}
	response := &mcBatchCreateResponse{Results: []mcBatchItemResult{}}
	modelCtx := mcModelContext(ctx, actor)
	keySaved := false
	storedKey, hasStoredKey := mcDecryptConnectionKey(conn.KeyCiphertext)
	storedKeySaved := false
	for _, item := range items {
		result := mcBatchItemResult{Name: strings.TrimSpace(item.Name), Type: item.Type,
			DisplayName: strings.TrimSpace(item.DisplayName)}
		fail := func(message string, retryable bool) {
			result.Error = message
			result.Retryable = retryable
			response.Results = append(response.Results, result)
			response.Failed++
		}
		name := strings.TrimSpace(item.Name)
		kind := item.Type
		switch kind {
		case types.ModelTypeKnowledgeQA, types.ModelTypeEmbedding, types.ModelTypeRerank, types.ModelTypeVLLM:
		default:
			fail("请选择有效的模型用途", false)
			continue
		}
		if item.Provider != "" && strings.TrimSpace(item.Provider) != conn.Provider {
			fail("服务商与连接不一致", false)
			continue
		}
		if item.BaseURL != "" && mcCanonicalBase(item.BaseURL) != connBase {
			fail("模型地址必须与连接地址一致", false)
			continue
		}
		params := types.ModelParameters{}
		if item.Parameters != nil {
			params = *item.Parameters
		}
		if item.ContextWindow > 0 {
			params.ContextWindow = item.ContextWindow
		}
		if item.MaxOutputTokens > 0 {
			params.MaxOutputTokens = item.MaxOutputTokens
		}
		if item.MaxConcurrency > 0 {
			params.MaxConcurrency = item.MaxConcurrency
		}
		if item.SupportsVision != nil {
			params.SupportsVision = *item.SupportsVision
		}
		if message := mcMergeDeclaredDimension(&params, item); message != "" {
			fail(message, false)
			continue
		}
		if item.EmbeddingParams != nil {
			if item.EmbeddingParams.TruncatePromptTokens != nil && *item.EmbeddingParams.TruncatePromptTokens >= 0 {
				params.EmbeddingParameters.TruncatePromptTokens = *item.EmbeddingParams.TruncatePromptTokens
			}
			if item.EmbeddingParams.SupportsDimensionOverride != nil {
				params.EmbeddingParameters.SupportsDimensionOverride = *item.EmbeddingParams.SupportsDimensionOverride
			}
		}
		key := strings.TrimSpace(item.APIKey)
		if key == "" && params.APIKey != "" {
			key = strings.TrimSpace(params.APIKey)
		}
		if key != "" {
			if len(key) > 4096 || !discoveryKey.MatchString(key) {
				fail("请填写有效的 API Key", false)
				continue
			}
		} else {
			key = batchKey
		}
		if !mcValidModelName(name, key) {
			fail("请填写有效的模型 ID", false)
			continue
		}
		if kind == types.ModelTypeEmbedding {
			dimension := params.EmbeddingParameters.Dimension
			if dimension < 128 || dimension > 4096 {
				fail("向量模型必须提供实测维度（128-4096）", false)
				continue
			}
		}
		params.Provider = conn.Provider
		params.BaseURL = connBase
		params.APIKey = key
		if err := modelruntime.ValidateRow(name, kind, &params); err != nil {
			fail("模型参数无效", false)
			continue
		}
		source := item.Source
		if source == "" {
			source = types.ModelSourceRemote
		}
		if source != types.ModelSourceRemote && source != types.ModelSourceLocal {
			fail("模型来源无效", false)
			continue
		}
		if kind == types.ModelTypeEmbedding {
			if source != types.ModelSourceRemote {
				fail("无法实测向量维度：不支持本地向量模型", false)
				continue
			}
			measured, reason := mcMeasureEmbeddingDimension(ctx, name, &params)
			if reason != "" {
				fail("无法实测向量维度："+reason, false)
				continue
			}
			declared := params.EmbeddingParameters.Dimension
			if measured != declared {
				message := fmt.Sprintf("向量维度声明与实测不一致：声明 %d 维，实测 %d 维", declared, measured)
				if measured < 128 || measured > 4096 {
					message += "（实测值不在 128-4096 范围内）"
				}
				fail(message, false)
				continue
			}
		}
		model := types.Model{
			ID: uuid.NewString(), TenantID: types.DefaultBuiltinModelTenantID, Name: name, DisplayName: strings.TrimSpace(item.DisplayName),
			Type: kind, Source: source, Description: item.Description, Parameters: params,
			IsBuiltin: true, ManagedBy: types.BankModelManagedBy,
		}
		if err := s.models.CreateModel(modelCtx, &model); err != nil {
			fail("保存模型失败，可重试", true)
			continue
		}
		if model.ID == "" {
			model.ID = uuid.NewString()
		}
		if err := s.db.WithContext(ctx).Create(&modelConnectionMember{ModelID: model.ID, ConnectionID: conn.ID}).Error; err != nil {
			fail("保存模型归属失败，可重试", true)
			continue
		}
		result.ModelID = model.ID
		result.DisplayName = model.DisplayName
		result.OK = true
		response.Results = append(response.Results, result)
		response.Created++
		if key != "" {
			keySaved = true
			if hasStoredKey && key == storedKey {
				storedKeySaved = true
			}
		}
	}
	now := s.now().UTC()
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		if keySaved && response.Created > 0 {
			updates := map[string]any{"key_set_at": now, "updated_at": now, "updated_by": actor.UserID}
			query := tx.Model(&modelConnection{}).Where("id = ? AND deleted_at IS NULL", conn.ID)
			if storedKeySaved {
				updates["key_ciphertext"] = ""
				query = query.Where("key_ciphertext = ?", conn.KeyCiphertext)
			}
			if err := query.Updates(updates).Error; err != nil {
				return err
			}
		}
		return s.connectionAudit(ctx, tx, actor, "bank.model.connection.models", conn.ID, map[string]any{
			"ok": response.Failed == 0, "created": response.Created, "failed": response.Failed, "total": len(items),
		})
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

func mcCandidateTarget(base, provider, name string, kind types.ModelType) (string, string) {
	resolved, rejection := candidateResolve(base, provider, name, kind, nil)
	if rejection != "" {
		return "", rejection
	}
	targetPath := candidatePath(resolved, kind)
	if targetPath == "" {
		return "", "暂不支持该模型的检测协议"
	}
	return base + targetPath, ""
}

func mcMergeDeclaredDimension(params *types.ModelParameters, item mcCreateModelItem) string {
	declarations := []int{params.EmbeddingParameters.Dimension, item.Dimension}
	if item.EmbeddingParams != nil && item.EmbeddingParams.Dimension != nil {
		declarations = append(declarations, *item.EmbeddingParams.Dimension)
	}
	declared := 0
	for _, value := range declarations {
		if value == 0 {
			continue
		}
		if value < 0 {
			return "向量维度无效"
		}
		if declared != 0 && declared != value {
			return "向量维度声明冲突，请保持一致"
		}
		declared = value
	}
	params.EmbeddingParameters.Dimension = declared
	return ""
}

func mcMeasureEmbeddingDimension(
	ctx context.Context, name string, params *types.ModelParameters,
) (int, string) {
	result, rejection := probeModelCandidate(ctx, modelCandidate{
		discoveryInput: discoveryInput{
			discoveryGateway: discoveryGateway{BaseURL: params.BaseURL, ModelsURL: params.BaseURL + "/models"},
			APIKey:           params.APIKey,
		},
		Provider:           params.Provider,
		Name:               name,
		Type:               types.ModelTypeEmbedding,
		internalParameters: params,
	})
	if rejection != "" {
		return 0, rejection
	}
	if !result.OK || result.Dimension <= 0 {
		reason := strings.TrimSpace(result.Reason)
		if reason == "" {
			reason = "上游未返回有效向量"
		}
		return 0, reason
	}
	return result.Dimension, ""
}

type mcEmbeddingParametersPatch struct {
	Dimension                 *int  `json:"dimension"`
	TruncatePromptTokens      *int  `json:"truncate_prompt_tokens"`
	SupportsDimensionOverride *bool `json:"supports_dimension_override"`
}

func mcPatchAllowedFields() map[string]bool {
	keys := []string{
		"display_name", "name", "context_window", "max_output_tokens",
		"supports_vision", "max_concurrency", "dimension", "embedding_parameters",
		"temperature", "top_p", "spec", "custom_headers", "extra_config", "type",
	}
	out := make(map[string]bool, len(keys))
	for _, key := range keys {
		out[key] = true
	}
	return out
}

func mcDecodeOptionalFloat(raw json.RawMessage) (*float64, bool, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" {
		return nil, true, nil
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, false, err
	}
	return &value, true, nil
}

func (s *Service) patchAdminModel(ctx context.Context, actor Actor, id string, body []byte) (*connectionModelView, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	if err := s.requireConnectionAudit(); err != nil {
		return nil, err
	}
	if s.models == nil {
		return nil, ErrUnavailable
	}
	modelCtx := mcModelContext(ctx, actor)
	model, err := s.models.GetModelByID(modelCtx, id)
	if err != nil || model == nil || model.ID != id || !model.IsBuiltin {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalid
	}
	var fields map[string]json.RawMessage
	if len(bytes.TrimSpace(body)) == 0 || json.Unmarshal(body, &fields) != nil || fields == nil {
		return nil, invalid("请求参数格式错误")
	}
	allowed := mcPatchAllowedFields()
	changedNames := []string{}
	for key := range fields {
		if !allowed[key] {
			return nil, invalid("包含不可编辑的字段: " + key)
		}
		changedNames = append(changedNames, key)
	}
	if len(changedNames) == 0 {
		return nil, invalid("没有可更新的字段")
	}
	sort.Strings(changedNames)

	original := *model
	updated := *model
	if original.Parameters.ExtraConfig != nil {
		copied := make(map[string]string, len(original.Parameters.ExtraConfig))
		for k, v := range original.Parameters.ExtraConfig {
			copied[k] = v
		}
		updated.Parameters.ExtraConfig = copied
	}
	if original.Parameters.CustomHeaders != nil {
		copied := make(map[string]string, len(original.Parameters.CustomHeaders))
		for k, v := range original.Parameters.CustomHeaders {
			copied[k] = v
		}
		updated.Parameters.CustomHeaders = copied
	}
	modelChanged := false
	paramsChanged := false
	temperatureSet, topPSet := false, false
	var temperature, topP *float64
	if raw, ok := fields["type"]; ok {
		var kind string
		if json.Unmarshal(raw, &kind) != nil {
			return nil, invalid("模型用途格式无效")
		}
		if kind != "" && kind != string(model.Type) {
			return nil, invalid("已保存的模型不可修改用途，请新建模型")
		}
	}
	if raw, ok := fields["display_name"]; ok {
		var value *string
		if json.Unmarshal(raw, &value) != nil {
			return nil, invalid("显示名称格式无效")
		}
		name := ""
		if value != nil {
			name = strings.TrimSpace(*value)
		}
		if utf8.RuneCountInString(name) > types.ModelDisplayNameMaxLen {
			return nil, invalid("显示名称过长")
		}
		if updated.DisplayName != name {
			updated.DisplayName = name
			modelChanged = true
		}
	}
	if raw, ok := fields["name"]; ok {
		var value string
		if json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
			return nil, invalid("请填写有效的模型 ID")
		}
		value = strings.TrimSpace(value)
		if !mcValidModelName(value, updated.Parameters.APIKey) {
			return nil, invalid("请填写有效的模型 ID")
		}
		if updated.Name != value {
			updated.Name = value
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["context_window"]; ok {
		var value int
		if json.Unmarshal(raw, &value) != nil || value < 0 {
			return nil, invalid("上下文窗口无效")
		}
		if updated.Parameters.ContextWindow != value {
			updated.Parameters.ContextWindow = value
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["max_output_tokens"]; ok {
		var value int
		if json.Unmarshal(raw, &value) != nil || value < 0 {
			return nil, invalid("最大输出无效")
		}
		if updated.Parameters.MaxOutputTokens != value {
			updated.Parameters.MaxOutputTokens = value
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["max_concurrency"]; ok {
		var value int
		if json.Unmarshal(raw, &value) != nil || value < 0 {
			return nil, invalid("并发上限无效")
		}
		if updated.Parameters.MaxConcurrency != value {
			updated.Parameters.MaxConcurrency = value
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["supports_vision"]; ok {
		var value bool
		if json.Unmarshal(raw, &value) != nil {
			return nil, invalid("视觉能力格式无效")
		}
		if updated.Parameters.SupportsVision != value {
			updated.Parameters.SupportsVision = value
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["dimension"]; ok {
		if updated.Type != types.ModelTypeEmbedding {
			return nil, invalid("仅向量模型支持修改维度")
		}
		var value int
		if json.Unmarshal(raw, &value) != nil || value <= 0 || value > 65536 {
			return nil, invalid("向量维度无效")
		}
		if updated.Parameters.EmbeddingParameters.Dimension != value {
			updated.Parameters.EmbeddingParameters.Dimension = value
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["embedding_parameters"]; ok {
		if updated.Type != types.ModelTypeEmbedding {
			return nil, invalid("仅向量模型支持嵌入参数")
		}
		var patch mcEmbeddingParametersPatch
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&patch) != nil {
			return nil, invalid("嵌入参数格式无效")
		}
		if patch.Dimension != nil {
			if *patch.Dimension <= 0 || *patch.Dimension > 65536 {
				return nil, invalid("向量维度无效")
			}
			if updated.Parameters.EmbeddingParameters.Dimension != *patch.Dimension {
				updated.Parameters.EmbeddingParameters.Dimension = *patch.Dimension
				modelChanged = true
				paramsChanged = true
			}
		}
		if patch.TruncatePromptTokens != nil {
			if *patch.TruncatePromptTokens < 0 {
				return nil, invalid("截断长度无效")
			}
			if updated.Parameters.EmbeddingParameters.TruncatePromptTokens != *patch.TruncatePromptTokens {
				updated.Parameters.EmbeddingParameters.TruncatePromptTokens = *patch.TruncatePromptTokens
				modelChanged = true
				paramsChanged = true
			}
		}
		if patch.SupportsDimensionOverride != nil {
			if updated.Parameters.EmbeddingParameters.SupportsDimensionOverride != *patch.SupportsDimensionOverride {
				updated.Parameters.EmbeddingParameters.SupportsDimensionOverride = *patch.SupportsDimensionOverride
				modelChanged = true
				paramsChanged = true
			}
		}
	}
	if raw, ok := fields["temperature"]; ok {
		if updated.Type != types.ModelTypeKnowledgeQA {
			return nil, invalid("仅对话模型支持温度设置")
		}
		value, present, err := mcDecodeOptionalFloat(raw)
		if err != nil || !present || value != nil && (*value < 0 || *value > 2) {
			return nil, invalid("温度取值范围为 0 至 2")
		}
		temperature = value
		temperatureSet = true
	}
	if raw, ok := fields["top_p"]; ok {
		if updated.Type != types.ModelTypeKnowledgeQA {
			return nil, invalid("仅对话模型支持 Top-P 设置")
		}
		value, present, err := mcDecodeOptionalFloat(raw)
		if err != nil || !present || value != nil && (*value <= 0 || *value > 1) {
			return nil, invalid("Top-P 取值范围为大于 0 且不超过 1")
		}
		topP = value
		topPSet = true
	}
	if raw, ok := fields["spec"]; ok {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "null" || trimmed == "" {
			if updated.Parameters.Spec != nil {
				updated.Parameters.Spec = nil
				modelChanged = true
				paramsChanged = true
			}
		} else {
			var spec types.ModelSpecOverride
			if json.Unmarshal(raw, &spec) != nil {
				return nil, invalid("协议覆盖格式无效")
			}
			if !reflect.DeepEqual(updated.Parameters.Spec, &spec) {
				updated.Parameters.Spec = &spec
				modelChanged = true
				paramsChanged = true
			}
		}
	}
	if raw, ok := fields["custom_headers"]; ok {
		trimmed := strings.TrimSpace(string(raw))
		var headers map[string]string
		if trimmed != "null" && trimmed != "" {
			if json.Unmarshal(raw, &headers) != nil {
				return nil, invalid("请求头格式无效")
			}
		}
		if !reflect.DeepEqual(updated.Parameters.CustomHeaders, headers) {
			updated.Parameters.CustomHeaders = headers
			modelChanged = true
			paramsChanged = true
		}
	}
	if raw, ok := fields["extra_config"]; ok {
		trimmed := strings.TrimSpace(string(raw))
		var incoming map[string]string
		if trimmed != "null" && trimmed != "" {
			if json.Unmarshal(raw, &incoming) != nil {
				return nil, invalid("厂商字段格式无效")
			}
		}
		merged := dto.PreserveStoredSecretExtras(
			model.Parameters.ExtraConfig, incoming,
			dto.VendorRef{Provider: model.Parameters.Provider, BaseURL: model.Parameters.BaseURL},
			dto.VendorRef{Provider: updated.Parameters.Provider, BaseURL: updated.Parameters.BaseURL},
		)
		if !reflect.DeepEqual(updated.Parameters.ExtraConfig, merged) {
			updated.Parameters.ExtraConfig = merged
			modelChanged = true
			paramsChanged = true
		}
	}

	usage, err := s.loadConnectionUsageData(ctx, s.db.WithContext(ctx), []string{id})
	if err != nil {
		return nil, err
	}
	if updated.Type == types.ModelTypeEmbedding && usage.UsedEmbedding[id] {
		identityChanged := updated.Name != original.Name ||
			updated.Parameters.EmbeddingParameters.Dimension != original.Parameters.EmbeddingParameters.Dimension ||
			updated.Parameters.EmbeddingParameters.SupportsDimensionOverride != original.Parameters.EmbeddingParameters.SupportsDimensionOverride ||
			!reflect.DeepEqual(updated.Parameters.Spec, original.Parameters.Spec) ||
			!reflect.DeepEqual(updated.Parameters.ExtraConfig, original.Parameters.ExtraConfig)
		if identityChanged {
			return nil, mcInUseConflictFor(id, "embedding_in_use",
				"被知识库使用的向量模型身份字段已锁定，修改会使存量向量失效，请新建模型", usage)
		}
	}
	if paramsChanged || updated.Name != original.Name {
		if err := modelruntime.ValidateRow(updated.Name, updated.Type, &updated.Parameters); err != nil {
			return nil, invalid("模型参数无效")
		}
	}
	profile, err := mcConnectionProfileFor(s.db.WithContext(ctx), id)
	if err != nil {
		return nil, err
	}
	profileChanged := false
	var nextProfile modelProfile
	if profile != nil {
		nextProfile = *profile
	} else {
		nextProfile = modelProfile{ModelID: id}
	}
	if temperatureSet {
		nextProfile.Temperature = temperature
		profileChanged = true
	}
	if topPSet {
		nextProfile.TopP = topP
		profileChanged = true
	}
	if profileChanged {
		nextProfile.ModelID = id
		nextProfile.UpdatedAt = s.now().UTC()
	}
	if modelChanged {
		if err := s.models.UpdateModel(modelCtx, &updated); err != nil {
			return nil, ErrUnavailable
		}
	}
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		if profileChanged {
			if err := mcUpsertProfile(tx, nextProfile); err != nil {
				return err
			}
		}
		return s.connectionAudit(ctx, tx, actor, "bank.model.patch", id, map[string]any{
			"ok": true, "fields": len(changedNames),
		})
	})
	if err != nil {
		return nil, err
	}
	locked := mcLockedFields(&updated, usage)
	view := &connectionModelView{
		ID: updated.ID, Name: updated.Name, DisplayName: updated.DisplayName, Type: updated.Type,
		ContextWindow: updated.Parameters.ContextWindow, MaxOutputTokens: updated.Parameters.MaxOutputTokens,
		Status: updated.Status, LockedFields: locked, Deletable: updated.ManagedBy == types.BankModelManagedBy,
		Usage: connectionModelUsage{Libraries: int64(len(usage.Libraries[id])),
			DefaultFor: append([]string{}, usage.DefaultFor[id]...)},
	}
	if view.Usage.DefaultFor == nil {
		view.Usage.DefaultFor = []string{}
	}
	if updated.Type == types.ModelTypeEmbedding {
		view.Dimension = updated.Parameters.EmbeddingParameters.Dimension
	}
	if profileChanged {
		view.Temperature = nextProfile.Temperature
		view.TopP = nextProfile.TopP
	} else if profile != nil {
		view.Temperature = profile.Temperature
		view.TopP = profile.TopP
	}
	return view, nil
}

type mcUsageLibraryOut struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Space         string `json:"space"`
	Documents     int64  `json:"documents"`
	DocumentCount int64  `json:"document_count"`
	Dimension     int    `json:"dimension"`
}

type mcLongTermMemoryUsage struct {
	Bindings   []string             `json:"bindings"`
	Workspaces []mcWorkspaceBinding `json:"workspaces"`
}

type mcAdminModelUsage struct {
	ModelID        string                `json:"model_id"`
	Libraries      []mcUsageLibraryOut   `json:"libraries"`
	KnowledgeBases []mcUsageLibraryOut   `json:"knowledge_bases"`
	Total          int                   `json:"total"`
	DefaultFor     []string              `json:"default_for"`
	DefaultSlots   map[string]string     `json:"default_slots"`
	Defaults       map[string]string     `json:"defaults"`
	LongTermMemory mcLongTermMemoryUsage `json:"long_term_memory"`
	ChatHistory    []mcWorkspaceBinding  `json:"chat_history,omitempty"`
	WorkspaceDefs  []mcWorkspaceBinding  `json:"workspace_defaults,omitempty"`
	LockedFields   []string              `json:"locked_fields"`
}

func (s *Service) adminModelUsage(ctx context.Context, actor Actor, id string) (*mcAdminModelUsage, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalid
	}
	var model *types.Model
	if s.models != nil {
		found, err := s.models.GetModelByID(mcModelContext(ctx, actor), id)
		if err != nil || found == nil || found.ID != id {
			if errors.Is(err, ErrForbidden) {
				return nil, ErrForbidden
			}
			return nil, ErrNotFound
		}
		model = found
	} else {
		var row types.Model
		if err := s.db.WithContext(ctx).Where("id = ?", id).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		model = &row
	}
	if !model.IsBuiltin {
		return nil, ErrNotFound
	}
	usage, err := s.loadConnectionUsageData(ctx, s.db.WithContext(ctx), []string{id})
	if err != nil {
		return nil, err
	}
	defaults, err := mcEffectiveDefaults(ctx, s.db.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	libs := append([]mcUsageLibrary{}, usage.Libraries[id]...)
	sort.Slice(libs, func(i, j int) bool {
		if libs[i].Name != libs[j].Name {
			return libs[i].Name < libs[j].Name
		}
		return libs[i].ID < libs[j].ID
	})
	embeddingIDs := []string{}
	seenEmbedding := map[string]bool{}
	for _, lib := range libs {
		if lib.EmbeddingModelID != "" && !seenEmbedding[lib.EmbeddingModelID] {
			seenEmbedding[lib.EmbeddingModelID] = true
			embeddingIDs = append(embeddingIDs, lib.EmbeddingModelID)
		}
	}
	if model.Type == types.ModelTypeEmbedding && !seenEmbedding[model.ID] {
		seenEmbedding[model.ID] = true
		embeddingIDs = append(embeddingIDs, model.ID)
	}
	dimensions := map[string]int{}
	if model.Type == types.ModelTypeEmbedding {
		dimensions[model.ID] = model.Parameters.EmbeddingParameters.Dimension
	}
	if len(embeddingIDs) > 0 {
		var rows []struct {
			ID         string
			Parameters string
		}
		if err := s.db.WithContext(ctx).Table("models").
			Where("id IN ? AND deleted_at IS NULL", embeddingIDs).Select("id, parameters").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			var raw struct {
				EmbeddingParameters struct {
					Dimension int `json:"dimension"`
				} `json:"embedding_parameters"`
			}
			_ = json.Unmarshal([]byte(row.Parameters), &raw)
			if raw.EmbeddingParameters.Dimension > 0 {
				dimensions[row.ID] = raw.EmbeddingParameters.Dimension
			}
		}
	}
	out := &mcAdminModelUsage{
		ModelID: id, Libraries: make([]mcUsageLibraryOut, 0, len(libs)), Total: len(libs),
		DefaultFor:     []string{},
		DefaultSlots:   map[string]string{"text": defaults.Text, "embedding": defaults.Embedding, "rerank": defaults.Rerank},
		LongTermMemory: mcLongTermMemoryUsage{Bindings: []string{}, Workspaces: []mcWorkspaceBinding{}},
		LockedFields:   mcLockedFields(model, usage),
	}
	if out.LockedFields == nil {
		out.LockedFields = []string{}
	}
	slots := []struct {
		key string
		id  string
	}{{"text", defaults.Text}, {"embedding", defaults.Embedding}, {"rerank", defaults.Rerank}}
	for _, slot := range slots {
		if slot.id == id {
			out.DefaultFor = append(out.DefaultFor, slot.key)
		}
	}
	for _, lib := range libs {
		dimension := dimensions[lib.EmbeddingModelID]
		if dimension == 0 {
			dimension = model.Parameters.EmbeddingParameters.Dimension
		}
		out.Libraries = append(out.Libraries, mcUsageLibraryOut{
			ID: lib.ID, Name: lib.Name, Space: lib.Space, Documents: lib.Documents,
			DocumentCount: lib.Documents, Dimension: dimension,
		})
	}
	out.KnowledgeBases = append([]mcUsageLibraryOut{}, out.Libraries...)
	bindingSet := map[string]bool{}
	for _, workspace := range usage.Memory[id] {
		out.LongTermMemory.Workspaces = append(out.LongTermMemory.Workspaces, workspace)
		for _, binding := range workspace.Bindings {
			if !bindingSet[binding] {
				bindingSet[binding] = true
				out.LongTermMemory.Bindings = append(out.LongTermMemory.Bindings, binding)
			}
		}
	}
	sort.Strings(out.LongTermMemory.Bindings)
	if history := usage.ChatHistory[id]; len(history) > 0 {
		out.ChatHistory = append(out.ChatHistory, history...)
	}
	if defs := usage.WorkspaceDef[id]; len(defs) > 0 {
		out.WorkspaceDefs = append(out.WorkspaceDefs, defs...)
	}
	return out, nil
}
