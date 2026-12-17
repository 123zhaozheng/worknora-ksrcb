package bankspace

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func classificationLabels(input []string) []string {
	defaults := []string{"公开", "内部", "秘密", "机密"}
	if len(input) == 0 || len(input) > 12 {
		return defaults
	}
	var labels []string
	for _, label := range input {
		label = strings.TrimSpace(label)
		if label == "" || label == "未标注" || utf8.RuneCountInString(label) > 16 || slices.Contains(labels, label) {
			return defaults
		}
		labels = append(labels, label)
	}
	return labels
}

type Governance struct {
	KBID             string `gorm:"column:kb_id;primaryKey" json:"-"`
	TenantID         uint64 `json:"-"`
	Revision         int    `json:"revision"`
	Classification   bool   `json:"classification"`
	Sensitive        bool   `json:"sensitive"`
	Review           bool   `json:"review"`
	ReviewOwner      string `json:"review_owner"`
	ReviewDays       int    `json:"review_days"`
	Output           bool   `json:"output"`
	RestrictDownload bool   `json:"restrict_download"`
	RestrictPrint    bool   `json:"restrict_print"`
	Watermark        bool   `json:"watermark"`
}

func (Governance) TableName() string { return "bank_kb_governance" }

func (config *Governance) UnmarshalJSON(payload []byte) error {
	type snapshot Governance
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return err
	}
	for _, name := range []string{"revision", "classification", "sensitive", "review", "review_owner", "review_days", "output", "restrict_download", "restrict_print", "watermark"} {
		if len(fields[name]) == 0 || string(fields[name]) == "null" {
			return invalid("文档治理设置不完整")
		}
	}
	return json.Unmarshal(payload, (*snapshot)(config))
}

func (config Governance) forceWatermark() bool {
	return config.Output && config.Watermark
}

func (config Governance) blocksDownload(level Level) bool {
	return config.Output && config.RestrictDownload && level != LevelManage
}

func (config Governance) blocksPrint(level Level) bool {
	return config.Output && config.RestrictPrint && level != LevelManage
}

func governanceFor(db *gorm.DB, ids []string) (map[string]Governance, error) {
	configs := make(map[string]Governance)
	if len(ids) == 0 {
		return configs, nil
	}
	var rows []Governance
	err := db.Table("bank_kb_governance AS config").Select("config.*").
		Joins("JOIN knowledge_bases AS kb ON kb.id = config.kb_id AND kb.tenant_id = config.tenant_id").
		Where("config.kb_id IN ? AND kb.deleted_at IS NULL AND COALESCE(kb.type,'') IN ?", ids, []string{"", types.KnowledgeBaseTypeDocument}).
		Find(&rows).Error
	for _, row := range rows {
		configs[row.KBID] = row
	}
	return configs, err
}

func saveGovernance(db *gorm.DB, kb kbRow, config Governance) error {
	config.ReviewOwner = strings.TrimSpace(config.ReviewOwner)
	if config.Revision < 0 || config.ReviewDays < 0 || config.ReviewDays > 3650 ||
		utf8.RuneCountInString(config.ReviewOwner) > 64 ||
		config.Review && (config.ReviewOwner == "" || config.ReviewDays == 0) {
		return invalid("请填写责任人和 1 至 3650 天的复核周期")
	}
	if config.Output && !config.RestrictDownload && !config.RestrictPrint && !config.Watermark {
		return invalid("请至少选择一项下载、打印或水印约束")
	}
	config.KBID, config.TenantID = kb.ID, kb.TenantID
	config.Revision++
	var result *gorm.DB
	if config.Revision == 1 {
		result = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&config)
	} else {
		result = db.Model(&config).Where("tenant_id=? AND revision=?", kb.TenantID, config.Revision-1).
			Select("*").Omit("kb_id", "tenant_id").Updates(&config)
	}
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Service) governanceSettings(ctx context.Context, actor Actor, id string) (gin.H, error) {
	db := s.db.WithContext(ctx)
	kb, err := s.documentScope(db, actor, id, LevelManage)
	if err != nil {
		return nil, err
	}
	var settings struct {
		Governance
		DocumentPolicy types.DocumentPolicy
	}
	err = db.Table("knowledge_bases AS kb").Select("kb.document_policy, config.*").
		Joins("LEFT JOIN bank_kb_governance AS config ON config.kb_id=kb.id AND config.tenant_id=kb.tenant_id").
		Where("kb.id=? AND kb.tenant_id=? AND kb.deleted_at IS NULL", id, kb.TenantID).Take(&settings).Error
	return gin.H{"policy": settings.DocumentPolicy, "governance": settings.Governance, "labels": s.labels}, err
}

func (s *Service) registerGovernance(group *gin.RouterGroup) {
	group.GET("", func(c *gin.Context) {
		settings, err := s.governanceSettings(c.Request.Context(), actorOf(c), c.Param("kb_id"))
		reply(c, settings, err)
	})
	group.POST("/documents", func(c *gin.Context) {
		var input struct {
			IDs        []string `json:"ids" binding:"required,min=1,max=100,dive,required,max=64"`
			ReviewOnly bool     `json:"review_only"`
		}
		if !bind(c, &input) {
			return
		}
		items, err := s.documentNotices(c.Request.Context(), actorOf(c), c.Param("kb_id"), input.IDs, input.ReviewOnly)
		reply(c, items, err)
	})
	group.PUT("/documents/:doc", func(c *gin.Context) {
		var input markChange
		if !bind(c, &input) {
			return
		}
		err := s.changeMark(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.Param("doc"), input)
		reply(c, gin.H{}, err)
	})
	group.POST("/documents/:doc/print", func(c *gin.Context) {
		var input struct {
			UpdatedAt time.Time `json:"updated_at" binding:"required"`
		}
		if !bind(c, &input) {
			return
		}
		access, err := s.printAccess(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.Param("doc"), input.UpdatedAt)
		reply(c, access, err)
	})
}

func (s *Service) printAccess(ctx context.Context, actor Actor, id, docID string, updatedAt time.Time) (*MyAccess, error) {
	access, err := s.MyAccess(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !access.CanPrint {
		return nil, forbidden("当前权限不允许打印")
	}
	db := s.db.WithContext(ctx)
	kb, err := loadKB(db, id)
	if err != nil {
		return nil, err
	}
	if kb.Type != "" && kb.Type != types.KnowledgeBaseTypeDocument {
		return nil, invalid("仅文档库支持此操作")
	}
	query := db.Model(&types.Knowledge{}).Where("id=? AND knowledge_base_id=? AND tenant_id=? AND parse_status<>?", docID, kb.ID, kb.TenantID, types.ParseStatusDeleting)
	if !access.CanEdit {
		predicate, args := types.ReaderDocumentSQL("", types.BankDay(s.now()))
		query = viewerPlazaFilter(db, actor, []string{id}).apply(query, "knowledges.").Where(predicate, args...)
	}
	var file types.Knowledge
	if err := query.Select("id, updated_at").Take(&file).Error; err != nil {
		return nil, err
	}
	if !file.UpdatedAt.Equal(updatedAt) {
		return nil, ErrConflict
	}
	return access, nil
}
