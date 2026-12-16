package bankspace

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type modelDefaults struct {
	Text      string `json:"text" gorm:"column:text_id"`
	Embedding string `json:"embedding" gorm:"column:embedding_id"`
	Rerank    string `json:"rerank" gorm:"column:rerank_id"`
}

type modelEmbeddingChange struct {
	From         string `json:"from"`
	To           string `json:"to"`
	Acknowledged bool   `json:"acknowledged"`
}

type modelPolicy struct {
	Revision        int                   `json:"revision"`
	Defaults        modelDefaults         `json:"defaults" gorm:"embedded"`
	Checks          map[string]modelCheck `json:"checks" gorm:"-"`
	Origin          string                `json:"origin" gorm:"-"`
	EmbeddingChange *modelEmbeddingChange `json:"embedding_change,omitempty" gorm:"-"`
}

func (s *Service) policyAudit(ctx context.Context, tx *gorm.DB, actor Actor, action types.AuditAction, id string, details map[string]any) error {
	if s.search == nil || s.search.audit == nil {
		return ErrUnavailable
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	outcome := types.AuditOutcomeSuccess
	if details["ok"] == false {
		outcome = types.AuditOutcomeFailed
	}
	target := "model"
	if action == "bank.retrieval.update" {
		target = "retrieval"
	}
	return s.search.audit(tx).Log(ctx, &types.AuditLog{
		TenantID: 0, ActorUserID: actor.UserID, ActorRole: "system_admin", Action: action, TargetType: target,
		TargetID: id, Details: encoded, Outcome: outcome, CreatedAt: s.now().UTC(),
	})
}

func (s *Service) readPolicy(ctx context.Context) (modelPolicy, error) {
	var policy modelPolicy
	err := s.db.WithContext(ctx).Table("bank_model_policy").Where("id=1").Take(&policy).Error
	return policy, err
}

func (s *Service) adminPolicy(ctx context.Context, actor Actor) (*modelPolicy, map[string]*types.Model, error) {
	db := s.db.WithContext(ctx)
	if _, err := s.systemAdmin(db, actor); err != nil {
		return nil, nil, err
	}
	if s.models == nil {
		return nil, nil, ErrUnavailable
	}
	policy, err := s.readPolicy(ctx)
	if err != nil {
		return nil, nil, err
	}
	list, err := s.models.ListModels(withBankDefaults(ctx, modelDefaults{}))
	if err != nil {
		return nil, nil, ErrUnavailable
	}
	visible := map[string]*types.Model{}
	var shared []*types.Model
	for _, model := range list {
		if model == nil || !model.IsBuiltin {
			continue
		}
		visible[model.ID] = model
		if policy.Revision == 0 && model.Status == types.ModelStatusActive {
			original, err := s.models.GetModelByID(ctx, model.ID)
			if err != nil || original == nil || !original.IsBuiltin {
				return nil, nil, ErrUnavailable
			}
			if original.IsDefault {
				shared = append(shared, original)
			}
		}
	}
	policy.Origin = "bank"
	if policy.Revision == 0 {
		policy.Origin = "builtin"
		policy.Defaults = modelDefaults{
			Text:      LibraryModel(shared, types.ModelTypeKnowledgeQA).ID,
			Embedding: LibraryModel(shared, types.ModelTypeEmbedding).ID,
			Rerank:    LibraryModel(shared, types.ModelTypeRerank).ID,
		}
	}
	var checks []modelCheck
	if err := db.Find(&checks).Error; err != nil {
		return nil, nil, err
	}
	policy.Checks = make(map[string]modelCheck)
	for _, check := range checks {
		if model := visible[check.ModelID]; model != nil && model.UpdatedAt.UnixMicro() == check.ModelVersion {
			policy.Checks[model.ID] = check
		}
	}
	return &policy, visible, nil
}

func (s *Service) saveModelPolicy(ctx context.Context, actor Actor, input modelPolicy) (*modelPolicy, error) {
	current, visible, err := s.adminPolicy(ctx, actor)
	if err != nil {
		return nil, err
	}
	if current.Revision != input.Revision {
		return nil, ErrConflict
	}
	before, after := current.Defaults, input.Defaults
	if before == after {
		return current, nil
	}
	embeddingChanged := before.Embedding != after.Embedding
	if embeddingChanged {
		change := input.EmbeddingChange
		if change == nil || !change.Acknowledged ||
			change.From != before.Embedding ||
			change.To != after.Embedding {
			return nil, invalid("更换全行默认向量模型需要二次确认，且确认的原模型与目标模型必须与当前一致")
		}
	}
	// An existing deployment default is already effective. First save must
	// not require probing unrelated slots, but revalidate their identities.
	var verified []*types.Model
	changed := make(map[string]bool)
	for _, change := range []struct {
		kind     types.ModelType
		old, new string
	}{
		{types.ModelTypeKnowledgeQA, before.Text, after.Text},
		{types.ModelTypeEmbedding, before.Embedding, after.Embedding},
		{types.ModelTypeRerank, before.Rerank, after.Rerank},
	} {
		if change.old == change.new && (current.Revision > 0 || change.new == "") {
			continue
		}
		model := visible[change.new]
		if model == nil || !model.IsBuiltin || model.Type != change.kind || model.Status != types.ModelStatusActive {
			return nil, invalid("请选择用途一致、全行可用的模型")
		}
		changed[model.ID] = change.old != change.new
		if changed[model.ID] && !current.Checks[change.new].OK {
			return nil, invalid("请先检测该模型，检测通过后再切换")
		}
		verified = append(verified, model)
	}
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		for _, model := range verified {
			// An explicitly disabled provider cannot be selected by a stale
			// browser. Deployment models may predate connection backfill.
			var member modelConnectionMember
			found := tx.Where("model_id = ?", model.ID).Limit(1).Find(&member)
			if found.Error != nil {
				return found.Error
			}
			if found.RowsAffected > 0 {
				var conn modelConnection
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("id=? AND scope=? AND tenant_id IS NULL AND deleted_at IS NULL AND enabled=?",
						member.ConnectionID, connectionScopeBank, true).Take(&conn).Error; err != nil {
					return ErrConflict
				}
			} else if model.ManagedBy == types.BankModelManagedBy {
				return ErrConflict
			}
			var live types.Model
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("updated_at").
				Where("id=? AND is_builtin=? AND type=? AND status=?", model.ID, true, model.Type, types.ModelStatusActive).
				Take(&live).Error; err != nil || live.UpdatedAt.UnixMicro() != model.UpdatedAt.UnixMicro() {
				return ErrConflict
			}
			if !changed[model.ID] {
				continue
			}
			var proof modelCheck
			if err := tx.Where("model_id=? AND model_version=? AND ok=?", model.ID, live.UpdatedAt.UnixMicro(), true).
				Take(&proof).Error; err != nil {
				return ErrConflict
			}
		}
		result := tx.Table("bank_model_policy").Where("id=1 AND revision=?", current.Revision).
			Updates(map[string]any{"text_id": after.Text, "embedding_id": after.Embedding, "rerank_id": after.Rerank, "revision": current.Revision + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		details := map[string]any{"before": before, "after": after, "revision": current.Revision + 1}
		if embeddingChanged {
			details["embedding_change"] = map[string]any{
				"from": before.Embedding, "to": after.Embedding, "acknowledged": true,
			}
		}
		return s.policyAudit(ctx, tx, actor, "bank.model.defaults", "defaults", details)
	})
	if err != nil {
		return nil, err
	}
	current.Revision++
	current.Defaults, current.Origin = after, "bank"
	return current, nil
}

func (s *Service) registerModelPolicy(group *gin.RouterGroup) {
	group.GET("/admin/model-policy", func(c *gin.Context) {
		policy, _, err := s.adminPolicy(c.Request.Context(), actorOf(c))
		reply(c, policy, err)
	})
	group.PUT("/admin/model-policy", func(c *gin.Context) {
		var input modelPolicy
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if bind(c, &input) {
			policy, err := s.saveModelPolicy(c.Request.Context(), actorOf(c), input)
			reply(c, policy, err)
		}
	})
	group.POST("/admin/model-check", func(c *gin.Context) {
		var input struct {
			ID string `json:"id"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if bind(c, &input) {
			result, err := s.checkModel(c.Request.Context(), actorOf(c), input.ID)
			reply(c, result, err)
		}
	})
}

func withBankDefaults(ctx context.Context, defaults modelDefaults) context.Context {
	return context.WithValue(ctx, types.BankModelDefaultsContextKey, &types.DefaultSettings{
		ChatModelID: defaults.Text, EmbeddingModelID: defaults.Embedding, RerankModelID: defaults.Rerank,
	})
}

// bankRerankID is shared by the tool and HTTP retrieval paths. If the bank
// slot has not been populated yet, use exactly the same deployment fallback
// as the library preview; don't pick a caller's legacy preference.
func (s *Service) bankRerankID(ctx context.Context, defaults modelDefaults) (string, error) {
	if defaults.Rerank != "" {
		return defaults.Rerank, nil
	}
	list, err := s.models.ListModels(withBankDefaults(ctx, modelDefaults{}))
	if err != nil {
		return "", err
	}
	return LibraryModel(list, types.ModelTypeRerank).ID, nil
}

func (s *Service) auditModelWrite(c *gin.Context) {
	hybrid := c.FullPath() == "/api/v1/knowledge-bases/:id/hybrid-search"
	if hybrid || (c.FullPath() == "/api/v1/models" && c.Request.Method == http.MethodGet) {
		ctx := c.Request.Context()
		policy, err := s.readPolicy(ctx)
		if err != nil {
			fail(c, err)
			return
		}
		if hybrid {
			settings, err := s.retrievalSettings(ctx)
			if err != nil {
				fail(c, err)
				return
			}
			if !settings.Rerank {
				policy.Defaults.Rerank = ""
			} else {
				policy.Defaults.Rerank, err = s.bankRerankID(ctx, policy.Defaults)
				if err != nil {
					// An unavailable model should degrade to recall order.
					policy.Defaults.Rerank = ""
				}
			}
		}
		c.Request = c.Request.WithContext(withBankDefaults(ctx, policy.Defaults))
		return
	}
	// Keep historical IDs usable internally for already-indexed libraries,
	// not as an alternate management surface (including credential/debug URLs).
	if strings.HasPrefix(c.FullPath(), "/api/v1/models/:id") {
		var count int64
		if err := s.db.WithContext(c.Request.Context()).Model(&types.Model{}).
			Where("id=? AND is_builtin=?", c.Param("id"), true).Count(&count).Error; err != nil {
			fail(c, ErrUnavailable)
			return
		}
		if count == 0 {
			fail(c, ErrNotFound)
			return
		}
	}
	actor, ok := WebActor(c.Request.Context())
	if !ok {
		return
	}
	path := c.FullPath()
	switch path {
	case "/api/v1/models", "/api/v1/models/:id", "/api/v1/models/:id/credentials", "/api/v1/models/:id/credentials/:field", "/api/v1/models/:id/copy":
	case "/api/v1/initialization/remote/check", "/api/v1/initialization/embedding/test", "/api/v1/initialization/rerank/check",
		"/api/v1/initialization/asr/check", "/api/v1/initialization/multimodal/test":
		if err := s.checkCredentialTarget(c, true); err != nil {
			fail(c, err)
		}
		return
	default:
		return
	}
	if c.Request.Method == http.MethodGet {
		return
	}
	if path == "/api/v1/models/:id/copy" {
		fail(c, forbidden("请新建模型并单独配置凭据"))
	} else if path == "/api/v1/models/:id" && c.Request.Method == http.MethodPut {
		if s.guardUpstreamEmbeddingModelUpdate(c) {
			if err := s.checkCredentialTarget(c, false); err != nil {
				fail(c, err)
			}
		}
	}
	if !c.IsAborted() {
		c.Next()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
	defer cancel()
	_ = s.policyAudit(ctx, s.db.WithContext(ctx), actor, "bank.model.write", c.Param("id"), map[string]any{
		"method": c.Request.Method, "route": path, "ok": c.Writer.Status() < 400 && len(c.Errors) == 0,
	})
}

func (s *Service) checkCredentialTarget(c *gin.Context, testing bool) error {
	var request struct {
		ModelID    string                `json:"modelId"`
		BaseURL    string                `json:"baseUrl"`
		Provider   string                `json:"provider"`
		Parameters types.ModelParameters `json:"parameters"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil || json.Unmarshal(body, &request) != nil {
		return ErrInvalid
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if !testing {
		request.ModelID = c.Param("id")
		request.BaseURL, request.Provider = request.Parameters.BaseURL, request.Parameters.Provider
	}
	if request.ModelID == "" {
		return nil
	}
	model, err := s.models.GetModelByID(c.Request.Context(), request.ModelID)
	if err != nil || model == nil || !model.IsBuiltin {
		return ErrNotFound
	}
	stored := model.Parameters
	hasCredential := stored.APIKey != "" || stored.AppSecret != ""
	for key := range dto.SecretExtraConfigKeys(stored.Provider, stored.BaseURL) {
		hasCredential = hasCredential || stored.ExtraConfig[key] != ""
	}
	if !hasCredential {
		return nil
	}
	if strings.TrimRight(request.BaseURL, "/") != strings.TrimRight(stored.BaseURL, "/") || request.Provider != stored.Provider {
		return invalid("无法将原凭据用于其他地址或服务商。请新建连接或先清除原凭据")
	}
	return nil
}
