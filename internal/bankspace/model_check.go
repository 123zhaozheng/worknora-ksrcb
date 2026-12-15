package bankspace

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type modelCheck struct {
	ModelID      string    `json:"-" gorm:"primaryKey"`
	ModelVersion int64     `json:"-"`
	OK           bool      `json:"ok"`
	At           time.Time `json:"at"`
	LatencyMS    int64     `json:"latency_ms"`
}

func (modelCheck) TableName() string { return "bank_model_checks" }

func (s *Service) checkModel(ctx context.Context, actor Actor, id string) (*modelCheck, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		if errors.Is(err, ErrForbidden) {
			return nil, err
		}
		return nil, ErrUnavailable
	}
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalid
	}
	if s.models == nil {
		return nil, ErrUnavailable
	}
	probe, cancel := context.WithTimeout(types.WithExecutionTenant(ctx, actor.TenantID), 15*time.Second)
	defer cancel()
	model, err := s.models.GetModelByID(probe, id)
	if err != nil || model == nil || model.ID != id {
		return nil, ErrUnavailable
	}
	check := &modelCheck{ModelID: id, ModelVersion: model.UpdatedAt.UnixMicro()}
	started := time.Now()
	check.OK = s.probeModel(probe, model) && probe.Err() == nil
	check.LatencyMS = time.Since(started).Milliseconds()
	check.At = s.now().UTC()

	save, done := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer done()
	err = s.tx(save, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		var current types.Model
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("updated_at").
			Where("id = ? AND (tenant_id = ? OR is_builtin = ?)", id, actor.TenantID, true).Take(&current).Error; err != nil {
			return ErrUnavailable
		}
		upsert := clause.OnConflict{
			Columns:   []clause.Column{{Name: "model_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"model_version", "ok", "at", "latency_ms"}),
		}
		if current.UpdatedAt.UnixMicro() != check.ModelVersion {
			check.OK = false
			upsert.Where = clause.Where{Exprs: []clause.Expression{
				gorm.Expr("bank_model_checks.model_version = excluded.model_version"),
			}}
		}
		if err := tx.Clauses(upsert).Create(check).Error; err != nil {
			return ErrUnavailable
		}
		return s.policyAudit(save, tx, actor, "bank.model.check", id, map[string]any{"ok": check.OK})
	})
	if errors.Is(err, ErrForbidden) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	return check, nil
}

func modelCheckCredentials(model *types.Model) bool {
	params := model.Parameters
	if model.Source == types.ModelSourceLocal || strings.TrimSpace(params.APIKey) != "" {
		return true
	}
	resolved, err := modelruntime.Resolve(modelruntime.Ref{
		Provider: params.Provider, BaseURL: params.BaseURL, Model: model.Name,
		ModelType: model.Type, Extra: params.ExtraConfig, Override: params.Spec,
	})
	if err != nil {
		return false
	}
	vendor := resolved.Vendor
	protocol := vendor.API
	if model.Type == types.ModelTypeKnowledgeQA {
		protocol = resolved.API
	}
	auth := vendor.AuthStyleFor(protocol)
	return !vendor.RequiresAuth || auth == providers.AuthNone || auth == providers.AuthSigned ||
		params.APIKey == "" && strings.TrimSpace(vendor.DefaultAPIKey) != ""
}

func (s *Service) probeModel(ctx context.Context, model *types.Model) bool {
	if model.Status != types.ModelStatusActive || !modelCheckCredentials(model) || ctx.Err() != nil {
		return false
	}
	switch model.Type {
	case types.ModelTypeKnowledgeQA:
		client, err := s.models.GetChatModel(ctx, model.ID)
		if err != nil || client == nil {
			return false
		}
		reply, err := client.Chat(ctx, []chat.Message{{Role: "user", Content: "请只回复 OK。"}},
			&chat.ChatOptions{MaxTokens: 64, Isolated: true})
		return err == nil && reply != nil && strings.TrimSpace(reply.Content) != ""
	case types.ModelTypeEmbedding:
		dimension := model.Parameters.EmbeddingParameters.Dimension
		if dimension <= 0 {
			return false
		}
		client, err := s.models.GetEmbeddingModel(ctx, model.ID)
		if err != nil || client == nil {
			return false
		}
		vector, err := client.Embed(ctx, "蓝色的天空")
		if err != nil || len(vector) != dimension {
			return false
		}
		for _, value := range vector {
			if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
				return false
			}
		}
		return true
	case types.ModelTypeRerank:
		client, err := s.models.GetRerankModel(ctx, model.ID)
		if err != nil || client == nil {
			return false
		}
		docs := []string{"天空是蓝色的。", "草地是绿色的。"}
		results, err := client.Rerank(ctx, "天空是什么颜色？", docs)
		if err != nil || len(results) == 0 {
			return false
		}
		seen := make([]bool, len(docs))
		for _, result := range results {
			if result.Index < 0 || result.Index >= len(docs) || seen[result.Index] ||
				math.IsNaN(result.RelevanceScore) || math.IsInf(result.RelevanceScore, 0) {
				return false
			}
			seen[result.Index] = true
		}
		return true
	case types.ModelTypeVLLM:
		return s.probeVisionModel(ctx, model)
	default:
		return false
	}
}
