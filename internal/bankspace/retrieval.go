package bankspace

import (
	"context"
	"math"
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type retrievalPolicy struct {
	Revision  int     `json:"revision"`
	Mode      string  `json:"mode"`
	Recall    int     `json:"recall"`
	Rerank    bool    `json:"rerank"`
	TopK      int     `json:"top_k" gorm:"column:top_k"`
	Threshold float64 `json:"threshold"`
}

func (retrievalPolicy) TableName() string { return "bank_retrieval" }

func (policy retrievalPolicy) validate() error {
	if policy.Mode != "hybrid" && policy.Mode != "keyword" && policy.Mode != "vector" {
		return invalid("请选择混合、关键词或向量检索")
	}
	if policy.Recall < 10 || policy.Recall > 100 || policy.TopK < 1 || policy.TopK > 10 ||
		math.IsNaN(policy.Threshold) || policy.Threshold < 0 || policy.Threshold > 1 {
		return invalid("请检查召回深度、Top K 和重排阈值")
	}
	return nil
}

func (s *Service) retrievalSettings(ctx context.Context) (retrievalPolicy, error) {
	var settings retrievalPolicy
	err := s.db.WithContext(ctx).Where("id=1").Take(&settings).Error
	return settings, err
}

func (s *Service) updateRetrieval(ctx context.Context, actor Actor, settings retrievalPolicy) (retrievalPolicy, error) {
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		if err := settings.validate(); err != nil {
			return err
		}
		var before retrievalPolicy
		if err := tx.Where("id=1").Take(&before).Error; err != nil {
			return err
		}
		if before.Revision != settings.Revision {
			return ErrConflict
		}
		if before == settings {
			return nil
		}
		settings.Revision++
		update := tx.Model(&retrievalPolicy{}).Where("id=1 AND revision=?", before.Revision).Select("*").Updates(&settings)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrConflict
		}
		return s.policyAudit(ctx, tx, actor, "bank.retrieval.update", "retrieval", map[string]any{
			"before": before, "after": settings, "revision": settings.Revision,
		})
	})
	return settings, err
}

func (s *Service) registerRetrieval(group *gin.RouterGroup) {
	group.GET("/admin/retrieval", func(c *gin.Context) {
		ctx := c.Request.Context()
		if _, err := s.systemAdmin(s.db.WithContext(ctx), actorOf(c)); err != nil {
			fail(c, err)
			return
		}
		settings, err := s.retrievalSettings(ctx)
		reply(c, settings, err)
	})
	group.PUT("/admin/retrieval", func(c *gin.Context) {
		var input struct {
			Revision  *int     `json:"revision" binding:"required"`
			Mode      string   `json:"mode" binding:"required"`
			Recall    int      `json:"recall" binding:"required"`
			Rerank    *bool    `json:"rerank" binding:"required"`
			TopK      int      `json:"top_k" binding:"required"`
			Threshold *float64 `json:"threshold" binding:"required"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		if bind(c, &input) {
			settings, err := s.updateRetrieval(c.Request.Context(), actorOf(c), retrievalPolicy{
				Revision: *input.Revision, Mode: input.Mode, Recall: input.Recall, Rerank: *input.Rerank,
				TopK: input.TopK, Threshold: *input.Threshold,
			})
			reply(c, settings, err)
		}
	})
}

func (policy retrievalPolicy) params(query string, group []string, embeddingID, rerankID string) types.SearchParams {
	count := policy.Recall
	if !policy.Rerank {
		count, rerankID = policy.TopK, ""
	}
	return types.SearchParams{
		QueryText: query, MatchCount: count, KnowledgeBaseIDs: group, SkipContextEnrichment: true,
		DisableVectorMatch: embeddingID == "" || policy.Mode == "keyword", DisableKeywordsMatch: policy.Mode == "vector",
		Rerank: &types.RerankOptions{Enabled: &policy.Rerank, ModelID: rerankID, TopK: policy.TopK, Threshold: &policy.Threshold},
	}
}
