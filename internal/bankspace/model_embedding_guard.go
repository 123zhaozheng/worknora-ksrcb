package bankspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const embeddingInUseCode = "embedding_in_use"

// EmbeddingUsageLibrary is one knowledge base that still depends on an
// embedding model. It matches the frozen InUseConflict.libraries item
// contract used by the model service page.
type EmbeddingUsageLibrary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Documents int64  `json:"documents"`
}

// EmbeddingModelUsage is the complete reference inventory returned when a
// used embedding model's identity fields are about to change. Total counts
// distinct live knowledge bases; Libraries may be capped like the native
// model-in-use list while Total stays exact.
type EmbeddingModelUsage struct {
	Code           string                  `json:"code"`
	Libraries      []EmbeddingUsageLibrary `json:"libraries"`
	Total          int                     `json:"total"`
	Default        bool                    `json:"default_for_bank,omitempty"`
	LongTermMemory bool                    `json:"long_term_memory,omitempty"`
	ChatHistory    bool                    `json:"chat_history,omitempty"`
	KnowledgeItems int64                   `json:"knowledge_items,omitempty"`
}

// InUse reports whether any supported reference still points at the model.
func (u *EmbeddingModelUsage) InUse() bool {
	if u == nil {
		return false
	}
	return u.Total > 0 || len(u.Libraries) > 0 || u.KnowledgeItems > 0 ||
		u.Default || u.LongTermMemory || u.ChatHistory
}

func normalizeEmbeddingBaseURL(value string) string {
	value = strings.TrimSpace(value)
	for strings.HasSuffix(value, "/") {
		value = strings.TrimSuffix(value, "/")
	}
	return value
}

func embeddingSpecProtocol(model *types.Model) string {
	if model == nil || model.Parameters.Spec == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(model.Parameters.Spec.API))
}

// embeddingModelIdentityChanges lists the changed vector identity fields.
// Dimension changes are never treated as compatible even when the new model
// still produces vectors of the same numeric length.
func embeddingModelIdentityChanges(before, after *types.Model) []string {
	if before == nil || after == nil {
		return nil
	}
	fields := make([]string, 0, 8)
	if before.Type != after.Type {
		fields = append(fields, "type")
	}
	if before.Name != after.Name {
		fields = append(fields, "name")
	}
	if strings.ToLower(strings.TrimSpace(before.Parameters.Provider)) !=
		strings.ToLower(strings.TrimSpace(after.Parameters.Provider)) {
		fields = append(fields, "provider")
	}
	if normalizeEmbeddingBaseURL(before.Parameters.BaseURL) !=
		normalizeEmbeddingBaseURL(after.Parameters.BaseURL) {
		fields = append(fields, "base_url")
	}
	if before.Parameters.EmbeddingParameters.Dimension != after.Parameters.EmbeddingParameters.Dimension {
		fields = append(fields, "dimension")
	}
	if before.Parameters.EmbeddingParameters.SupportsDimensionOverride !=
		after.Parameters.EmbeddingParameters.SupportsDimensionOverride {
		fields = append(fields, "supports_dimension_override")
	}
	if embeddingSpecProtocol(before) != embeddingSpecProtocol(after) {
		fields = append(fields, "spec")
	}
	if before.Source != after.Source {
		fields = append(fields, "source")
	}
	return fields
}

// embeddingModelUsage collects every active reference to modelID:
// live knowledge bases, live knowledge rows, the bank-wide default embedding
// slot, and workspace long-term-memory / chat-history configuration.
func (s *Service) embeddingModelUsage(ctx context.Context, modelID string) (*EmbeddingModelUsage, error) {
	usage := &EmbeddingModelUsage{
		Code:      embeddingInUseCode,
		Libraries: make([]EmbeddingUsageLibrary, 0),
	}
	modelID = strings.TrimSpace(modelID)
	if modelID == "" || s.db == nil {
		return usage, nil
	}
	db := s.db.WithContext(ctx)

	var directTotal int64
	if err := db.Table("knowledge_bases").
		Where("deleted_at IS NULL AND embedding_model_id = ?", modelID).
		Count(&directTotal).Error; err != nil {
		return nil, err
	}

	var knowledgeTotal int64
	if err := db.Table("knowledges").
		Where("deleted_at IS NULL AND embedding_model_id = ?", modelID).
		Count(&knowledgeTotal).Error; err != nil {
		return nil, err
	}
	usage.KnowledgeItems = knowledgeTotal

	type kbRow struct {
		ID   string
		Name string
	}
	var directRows []kbRow
	limit := types.ModelUsageListLimit
	if err := db.Table("knowledge_bases").Select("id, name").
		Where("deleted_at IS NULL AND embedding_model_id = ?", modelID).
		Order("name, id").Limit(limit).Find(&directRows).Error; err != nil {
		return nil, err
	}

	var extraRows []kbRow
	var extraTotal int64
	if knowledgeTotal > 0 {
		var knowledgeKBIDs []string
		if err := db.Table("knowledges").
			Where("deleted_at IS NULL AND embedding_model_id = ?", modelID).
			Distinct().Pluck("knowledge_base_id", &knowledgeKBIDs).Error; err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(knowledgeKBIDs))
		seen := make(map[string]bool, len(knowledgeKBIDs))
		for _, id := range knowledgeKBIDs {
			id = strings.TrimSpace(id)
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			if err := db.Table("knowledge_bases").
				Where("deleted_at IS NULL AND COALESCE(embedding_model_id, '') <> ? AND id IN ?", modelID, ids).
				Count(&extraTotal).Error; err != nil {
				return nil, err
			}
			remaining := limit - len(directRows)
			if remaining < 0 {
				remaining = 0
			}
			if remaining > 0 && extraTotal > 0 {
				if err := db.Table("knowledge_bases").Select("id, name").
					Where("deleted_at IS NULL AND COALESCE(embedding_model_id, '') <> ? AND id IN ?", modelID, ids).
					Order("name, id").Limit(remaining).Find(&extraRows).Error; err != nil {
					return nil, err
				}
			}
		}
	}
	usage.Total = int(directTotal + extraTotal)

	rows := make([]kbRow, 0, len(directRows)+len(extraRows))
	rows = append(rows, directRows...)
	rows = append(rows, extraRows...)
	if len(rows) > 0 {
		kbIDs := make([]string, 0, len(rows))
		for _, row := range rows {
			kbIDs = append(kbIDs, row.ID)
		}
		type documentCount struct {
			KnowledgeBaseID string `gorm:"column:knowledge_base_id"`
			Total           int64  `gorm:"column:total"`
		}
		var counts []documentCount
		if err := db.Table("knowledges").
			Select("knowledge_base_id, COUNT(*) AS total").
			Where("deleted_at IS NULL AND knowledge_base_id IN ?", kbIDs).
			Group("knowledge_base_id").Find(&counts).Error; err != nil {
			return nil, err
		}
		byKB := make(map[string]int64, len(counts))
		for _, row := range counts {
			byKB[row.KnowledgeBaseID] = row.Total
		}
		for _, row := range rows {
			usage.Libraries = append(usage.Libraries, EmbeddingUsageLibrary{
				ID: row.ID, Name: row.Name, Documents: byKB[row.ID],
			})
		}
	}

	policy, err := s.readPolicy(ctx)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		policy = modelPolicy{}
	}
	if policy.Defaults.Embedding == modelID {
		usage.Default = true
	}
	if policy.Revision == 0 && !usage.Default {
		var builtinDefaults int64
		if err := db.Model(&types.Model{}).
			Where("id = ? AND is_builtin = ? AND is_default = ? AND type = ? AND status = ?",
				modelID, true, true, types.ModelTypeEmbedding, types.ModelStatusActive).
			Count(&builtinDefaults).Error; err != nil {
			return nil, err
		}
		usage.Default = builtinDefaults > 0
	}

	type tenantRefs struct {
		ID                uint64
		ChatHistoryConfig sql.NullString `gorm:"column:chat_history_config"`
		MemoryConfig      sql.NullString `gorm:"column:memory_config"`
	}
	var tenants []tenantRefs
	if err := db.Table("tenants").
		Select("id, chat_history_config, memory_config").
		Where("deleted_at IS NULL").Find(&tenants).Error; err != nil {
		return nil, err
	}
	for _, tenant := range tenants {
		if !usage.ChatHistory && tenant.ChatHistoryConfig.Valid {
			raw := strings.TrimSpace(tenant.ChatHistoryConfig.String)
			if raw != "" && raw != "null" {
				var cfg types.ChatHistoryConfig
				if json.Unmarshal([]byte(raw), &cfg) == nil &&
					strings.TrimSpace(cfg.EmbeddingModelID) == modelID {
					usage.ChatHistory = true
				}
			}
		}
		if !usage.LongTermMemory && tenant.MemoryConfig.Valid {
			raw := strings.TrimSpace(tenant.MemoryConfig.String)
			if raw != "" && raw != "null" {
				var cfg types.MemoryConfig
				if json.Unmarshal([]byte(raw), &cfg) == nil &&
					(strings.TrimSpace(cfg.EmbeddingModelID) == modelID ||
						strings.TrimSpace(cfg.ExtractModelID) == modelID) {
					usage.LongTermMemory = true
				}
			}
		}
		if usage.ChatHistory && usage.LongTermMemory {
			break
		}
	}
	return usage, nil
}

// embeddingModelsInUse returns the subset of modelIDs that are currently
// referenced as embedding models. Connection updates (address / disable /
// delete) call this to enforce V2 without assuming the connection only holds
// one vector model.
func (s *Service) embeddingModelsInUse(ctx context.Context, modelIDs []string) ([]*EmbeddingModelUsage, error) {
	seen := map[string]bool{}
	out := make([]*EmbeddingModelUsage, 0)
	for _, id := range modelIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		usage, err := s.embeddingModelUsage(ctx, id)
		if err != nil {
			return nil, err
		}
		if usage.InUse() {
			out = append(out, usage)
		}
	}
	return out, nil
}

// checkEmbeddingModelChange returns a conflict only when before is an embedding
// model whose identity fields changed while it is still in use. Non-embedding
// models (chat, rerank, vlm, asr) are never touched by the vector lock.
func (s *Service) checkEmbeddingModelChange(
	ctx context.Context, before, after *types.Model,
) (*EmbeddingModelUsage, []string, error) {
	if before == nil || after == nil || before.Type != types.ModelTypeEmbedding {
		return nil, nil, nil
	}
	fields := embeddingModelIdentityChanges(before, after)
	if len(fields) == 0 {
		return nil, nil, nil
	}
	usage, err := s.embeddingModelUsage(ctx, before.ID)
	if err != nil {
		return nil, nil, err
	}
	if !usage.InUse() {
		return nil, nil, nil
	}
	return usage, fields, nil
}

func embeddingInUseMessage(usage *EmbeddingModelUsage) string {
	switch {
	case usage != nil && usage.Total > 0:
		return fmt.Sprintf("该向量模型正被 %d 个知识库使用，修改会使存量向量失效，请新建模型", usage.Total)
	case usage != nil && usage.KnowledgeItems > 0:
		return "该向量模型仍被知识条目引用，修改会使存量向量失效，请新建模型"
	case usage != nil && usage.Default:
		return "该模型是全行默认向量模型，修改会使存量向量失效，请新建模型"
	case usage != nil && usage.LongTermMemory:
		return "该向量模型正被长期记忆配置引用，修改会使存量向量失效，请新建模型"
	case usage != nil && usage.ChatHistory:
		return "该向量模型正被对话历史配置引用，修改会使存量向量失效，请新建模型"
	default:
		return "该向量模型正在使用中，修改会使存量向量失效，请新建模型"
	}
}

func writeEmbeddingInUse(c *gin.Context, usage *EmbeddingModelUsage, fields []string) {
	if usage == nil {
		usage = &EmbeddingModelUsage{Code: embeddingInUseCode, Libraries: []EmbeddingUsageLibrary{}}
	}
	if usage.Libraries == nil {
		usage.Libraries = []EmbeddingUsageLibrary{}
	}
	message := embeddingInUseMessage(usage)
	payload := gin.H{
		"code":             embeddingInUseCode,
		"libraries":        usage.Libraries,
		"total":            usage.Total,
		"default_for_bank": usage.Default,
		"long_term_memory": usage.LongTermMemory,
		"chat_history":     usage.ChatHistory,
		"knowledge_items":  usage.KnowledgeItems,
		"locked_fields":    fields,
	}
	c.AbortWithStatusJSON(http.StatusConflict, gin.H{
		"success":   false,
		"message":   message,
		"code":      embeddingInUseCode,
		"libraries": usage.Libraries,
		"total":     usage.Total,
		"data":      payload,
		"error": gin.H{
			"code":    embeddingInUseCode,
			"message": message,
			"details": payload,
		},
	})
}

// guardEmbeddingModelChange is the reusable HTTP guard for admin model edit
// handlers. It writes the 409 usage-list response itself and returns false
// when the write must stop.
func (s *Service) guardEmbeddingModelChange(c *gin.Context, before, after *types.Model) bool {
	usage, fields, err := s.checkEmbeddingModelChange(c.Request.Context(), before, after)
	if err != nil {
		fail(c, err)
		return false
	}
	if usage != nil {
		writeEmbeddingInUse(c, usage, fields)
		return false
	}
	return true
}

type upstreamModelUpdatePayload struct {
	Name        string                `json:"name"`
	DisplayName *string               `json:"display_name"`
	Description string                `json:"description"`
	Parameters  types.ModelParameters `json:"parameters"`
	Source      types.ModelSource     `json:"source"`
	Type        types.ModelType       `json:"type"`
}

// effectiveUpstreamModelUpdate mirrors the field merge performed by the
// native PUT /models/:id handler closely enough to compare vector identity.
func effectiveUpstreamModelUpdate(stored *types.Model, req upstreamModelUpdatePayload) *types.Model {
	updated := *stored
	if req.Name != "" {
		updated.Name = req.Name
	}
	if req.DisplayName != nil {
		updated.DisplayName = *req.DisplayName
	}
	updated.Description = req.Description
	params := req.Parameters
	params.ParameterSize = stored.Parameters.ParameterSize
	if params.InterfaceType == "" {
		params.InterfaceType = stored.Parameters.InterfaceType
	}
	if params.AppID == "" {
		params.AppID = stored.Parameters.AppID
	}
	params.APIKey = stored.Parameters.APIKey
	params.AppSecret = stored.Parameters.AppSecret
	updated.Parameters = params
	if req.Source != "" {
		updated.Source = req.Source
	}
	if req.Type != "" {
		updated.Type = req.Type
	}
	return &updated
}

// guardUpstreamEmbeddingModelUpdate intercepts a direct native
// PUT /api/v1/models/:id before the upstream handler mutates a used embedding
// model's identity fields. The request body is restored so the rest of the
// middleware chain and the native handler see it unchanged.
func (s *Service) guardUpstreamEmbeddingModelUpdate(c *gin.Context) bool {
	if c.Request == nil || c.Request.Method != http.MethodPut ||
		c.FullPath() != "/api/v1/models/:id" || s.models == nil {
		return true
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if len(bytes.TrimSpace(body)) == 0 {
		return true
	}
	var req upstreamModelUpdatePayload
	if json.Unmarshal(body, &req) != nil {
		// Let the native handler / credential check emit its normal 400.
		return true
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		return true
	}
	stored, err := s.models.GetModelByID(c.Request.Context(), id)
	if err != nil || stored == nil || stored.Type != types.ModelTypeEmbedding {
		// Unknown ids and non-embedding models are handled by upstream.
		return true
	}
	after := effectiveUpstreamModelUpdate(stored, req)
	return s.guardEmbeddingModelChange(c, stored, after)
}
