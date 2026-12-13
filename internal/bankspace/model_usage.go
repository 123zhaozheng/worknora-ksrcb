package bankspace

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type ModelSlot struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Dimension int    `json:"dimension,omitempty"`
	Source    string `json:"source"`
	Error     string `json:"error,omitempty"`
}

type modelUsage struct {
	Text      ModelSlot `json:"text"`
	Embedding ModelSlot `json:"embedding"`
	Rerank    ModelSlot `json:"rerank"`
}

func modelSlot(model *types.Model, source string) ModelSlot {
	if model == nil || model.ID == "" || model.Status != types.ModelStatusActive {
		return ModelSlot{Source: "unavailable", Error: "模型不可用"}
	}
	slot := ModelSlot{ID: model.ID, Name: firstText(model.DisplayName, model.Name), Source: source, Provider: model.Parameters.Provider}
	if model.Type == types.ModelTypeEmbedding {
		slot.Dimension = model.Parameters.EmbeddingParameters.Dimension
	}
	return slot
}

func selectedSlot(list []*types.Model, kind types.ModelType, id, source string) ModelSlot {
	for _, model := range list {
		if model != nil && model.ID == id && model.Type == kind {
			return modelSlot(model, source)
		}
	}
	return ModelSlot{Source: "unavailable", Error: "模型不可用或当前工作区不可见"}
}

func LibraryModel(list []*types.Model, kind types.ModelType) ModelSlot {
	var workspace, defaults, shared []*types.Model
	for _, model := range list {
		if model == nil || model.Type != kind {
			continue
		}
		switch {
		case slices.Contains(model.DefaultFor, string(kind)):
			workspace = append(workspace, model)
		case model.IsBuiltin && model.IsDefault:
			defaults = append(defaults, model)
		case model.IsBuiltin && model.Status == types.ModelStatusActive:
			shared = append(shared, model)
		}
	}
	for index, candidates := range [][]*types.Model{workspace, defaults, shared} {
		if len(candidates) > 1 {
			return ModelSlot{Source: "unavailable", Error: "存在多个候选，请联系平台管理员指定唯一默认项"}
		}
		if len(candidates) == 1 {
			return modelSlot(candidates[0], []string{"workspace", "builtin", "single"}[index])
		}
	}
	return ModelSlot{Source: "missing", Error: "未配置，请联系平台管理员"}
}

func rerankSlot(ctx context.Context, list []*types.Model) ModelSlot {
	if tenant, ok := types.TenantInfoFromContext(ctx); ok && tenant != nil && tenant.RetrievalConfig != nil {
		if id := tenant.RetrievalConfig.RerankModelID; id != "" {
			return selectedSlot(list, types.ModelTypeRerank, id, "tenant")
		}
	}
	model := types.PickDefaultModel(list, types.ModelTypeRerank)
	if model == nil {
		return ModelSlot{Source: "missing"}
	}
	source := "auto"
	if slices.Contains(model.DefaultFor, string(model.Type)) {
		source = "workspace"
	} else if model.IsBuiltin && model.IsDefault {
		source = "builtin"
	}
	return modelSlot(model, source)
}

func policySlot(list []*types.Model, kind types.ModelType, id string) ModelSlot {
	if id == "" {
		return LibraryModel(list, kind)
	}
	for _, model := range list {
		if model != nil && model.Type == kind && model.ID == id && model.IsBuiltin {
			return modelSlot(model, "bank")
		}
	}
	return ModelSlot{Source: "unavailable", Error: "指定的全行模型不可用"}
}

func (s *Service) validateLibraryBinding(c *gin.Context) {
	if c.Request.Method != http.MethodPost || c.FullPath() != "/api/v1/knowledge-bases" {
		return
	}
	ctx := c.Request.Context()
	actor, web := WebActor(ctx)
	if !web {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	var request types.KnowledgeBase
	if err != nil || json.Unmarshal(body, &request) != nil {
		fail(c, invalid("知识库参数无效"))
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	usage, err := s.modelUsage(ctx, actor, "", "")
	if err != nil {
		fail(c, err)
		return
	}
	if usage.Text.ID == "" || usage.Embedding.ID == "" ||
		request.EmbeddingModelID != usage.Embedding.ID || request.SummaryModelID != usage.Text.ID {
		fail(c, detailed{ErrConflict, "模型配置已变化或未就绪，请刷新建库预览后重试"})
	}
}

func (s *Service) modelUsage(ctx context.Context, actor Actor, kbID, departmentID string) (*modelUsage, error) {
	if s.models == nil {
		return nil, ErrUnavailable
	}
	db, user, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	if departmentID != "" && (kbID != "" || !user.administers(departmentID)) {
		return nil, ErrForbidden
	}
	list, err := s.models.ListModels(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	usage := &modelUsage{Rerank: rerankSlot(ctx, list)}
	policy, err := s.readPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if policy.Defaults.Rerank != "" {
		usage.Rerank = policySlot(list, types.ModelTypeRerank, policy.Defaults.Rerank)
	}
	settings, err := s.retrievalSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !settings.Rerank {
		usage.Rerank = ModelSlot{Source: "disabled", Name: "按召回顺序"}
	}
	if kbID != "" {
		access, err := s.MyAccess(ctx, actor, kbID)
		if err != nil || !access.CanEdit {
			return nil, ErrForbidden
		}
		var kb types.KnowledgeBase
		if err := db.Select("embedding_model_id", "summary_model_id").Where("id=?", kbID).Take(&kb).Error; err != nil {
			return nil, ErrUnavailable
		}
		usage.Text = selectedSlot(list, types.ModelTypeKnowledgeQA, kb.SummaryModelID, "bound")
		usage.Embedding = selectedSlot(list, types.ModelTypeEmbedding, kb.EmbeddingModelID, "bound")
		return usage, nil
	}
	if departmentID != "" {
		dept, err := loadDepartment(db, departmentID)
		if err != nil || !dept.Enabled {
			return nil, ErrForbidden
		}
		tenant := types.Tenant{ID: actor.TenantID}
		if dept.TenantID != nil {
			tenant.ID = *dept.TenantID
			if err := db.Select("id", "default_settings").Take(&tenant).Error; err != nil {
				return nil, ErrUnavailable
			}
		}
		deptCtx := context.WithValue(types.WithExecutionTenant(ctx, tenant.ID), types.TenantInfoContextKey, &tenant)
		list, err = s.models.ListModels(deptCtx)
		if err != nil {
			return nil, ErrUnavailable
		}
	}
	usage.Text = policySlot(list, types.ModelTypeKnowledgeQA, policy.Defaults.Text)
	usage.Embedding = policySlot(list, types.ModelTypeEmbedding, policy.Defaults.Embedding)
	return usage, nil
}
