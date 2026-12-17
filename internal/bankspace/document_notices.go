package bankspace

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type documentMark struct {
	KBID            string `gorm:"column:kb_id;primaryKey"`
	DocumentID      string `gorm:"primaryKey"`
	Revision        int
	Classification  *string
	ReviewedOn      string
	ReviewedVersion string
}

func (documentMark) TableName() string { return "bank_document_marks" }

type markChange struct {
	Revision       int       `json:"revision"`
	ConfigRevision int       `json:"config_revision"`
	Classification *string   `json:"classification,omitempty"`
	Reviewed       bool      `json:"reviewed,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type reviewNotice struct {
	Owner   string `json:"owner,omitempty"`
	Last    string `json:"last,omitempty"`
	Next    string `json:"next,omitempty"`
	Overdue bool   `json:"overdue"`
}

type documentNotice struct {
	Revision       int              `json:"revision"`
	ConfigRevision int              `json:"config_revision"`
	Classification *string          `json:"classification,omitempty"`
	Review         *reviewNotice    `json:"review,omitempty"`
	Sensitive      *SensitiveResult `json:"sensitive,omitempty"`
}

func marksFor(db *gorm.DB, ids []string) (map[string]documentMark, error) {
	marks := make(map[string]documentMark)
	if len(ids) == 0 {
		return marks, nil
	}
	var rows []documentMark
	err := db.Table("bank_document_marks AS marks").Select("marks.*").
		Joins("JOIN knowledges AS doc ON doc.id=marks.document_id AND doc.knowledge_base_id=marks.kb_id").
		Where("marks.document_id IN ? AND doc.deleted_at IS NULL", ids).Find(&rows).Error
	for _, mark := range rows {
		marks[mark.DocumentID] = mark
	}
	return marks, err
}

func (s *Service) noticeFor(config Governance, doc types.Knowledge, mark documentMark, today string) documentNotice {
	notice := documentNotice{Revision: mark.Revision, ConfigRevision: config.Revision}
	if !config.Classification && !config.Review {
		return notice
	}
	metadata, _ := doc.CustomMetadata.Map()
	value := func(keys ...string) string {
		for _, key := range keys {
			if text, ok := metadata[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		return ""
	}
	if config.Classification {
		label := value("classification", "密级", "security_level")
		if mark.Classification != nil {
			label = *mark.Classification
		}
		if !slices.Contains(s.labels, label) {
			label = ""
		}
		notice.Classification = &label
	}
	if config.Review && doc.Current(today) {
		last := firstText(mark.ReviewedOn, value("last_review", "上次复核"))
		if mark.ReviewedVersion != "" && mark.ReviewedVersion != doc.UpdatedAt.UTC().Format(time.RFC3339Nano) {
			last = ""
		}
		if !validDay(last) || last > today {
			last = ""
		}
		base := last
		if base == "" && !doc.CreatedAt.IsZero() {
			base = types.BankDay(doc.CreatedAt)
		}
		review := &reviewNotice{Last: last, Owner: firstText(value("responsible_person", "责任人"), config.ReviewOwner)}
		if date, err := time.Parse(time.DateOnly, base); err == nil {
			review.Next = date.AddDate(0, 0, config.ReviewDays).Format(time.DateOnly)
			review.Overdue = review.Next < today
		}
		notice.Review = review
	}
	return notice
}

func (s *Service) documentNotices(ctx context.Context, actor Actor, id string, ids []string, reviewOnly bool) (map[string]documentNotice, error) {
	db, viewer, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	kb, decision, access, err := s.libraryFor(db, viewer, id)
	if err != nil {
		return nil, err
	}
	if access.Level == LevelNone && s.nativeReadRole(ctx, actor, id) != "" {
		access.Level = LevelRead
	}
	if !access.Level.AtLeast(LevelSearchOnly) || kb.Type != "" && kb.Type != types.KnowledgeBaseTypeDocument {
		return nil, ErrForbidden
	}
	configs, err := governanceFor(db, []string{id})
	if err != nil {
		return nil, err
	}
	config := configs[id]
	result := make(map[string]documentNotice)
	edit := access.Level.AtLeast(LevelEdit)
	scan := config.Sensitive && edit && !reviewOnly
	if !scan && !config.Review && (!config.Classification || reviewOnly) {
		return result, nil
	}
	today := types.BankDay(s.now())
	query := db.Where("knowledge_base_id=? AND tenant_id=? AND id IN ? AND parse_status<>?", id, kb.TenantID, ids, types.ParseStatusDeleting)
	predicate, args := types.ReaderDocumentSQL("", today)
	if !edit || reviewOnly {
		query = plazaFilter{ids: decision.plazaRestricted(LevelRead)}.apply(query, "knowledges.").Where(predicate, args...)
	}
	var docs []struct {
		types.Knowledge
		Reviewable bool
	}
	fields := "id, created_at, updated_at, parse_status, custom_metadata, document_state, effective_from, valid_through, withdrawn_on, replaced_on"
	fields += ", CASE WHEN " + predicate + " AND parse_status=? THEN true ELSE false END AS reviewable"
	if err := query.Model(&types.Knowledge{}).Select(fields, append(args, types.ParseStatusCompleted)...).Find(&docs).Error; err != nil {
		return nil, err
	}
	visible := make([]string, 0, len(docs))
	for _, doc := range docs {
		visible = append(visible, doc.ID)
	}
	marks, err := marksFor(db, visible)
	if err != nil {
		return nil, err
	}
	var scans map[string]SensitiveResult
	if scan && len(visible) > 0 {
		scans = scanSensitive(db, kb, visible)
		var latest []types.Knowledge
		if err := db.Select("id, updated_at, parse_status").Where("id IN ? AND tenant_id=? AND knowledge_base_id=?", visible, kb.TenantID, id).Find(&latest).Error; err != nil {
			return nil, err
		}
		versions := make(map[string]types.Knowledge, len(latest))
		for _, file := range latest {
			versions[file.ID] = file
		}
		for _, file := range docs {
			current, ok := versions[file.ID]
			if !ok || !file.UpdatedAt.Equal(current.UpdatedAt) || file.ParseStatus != current.ParseStatus {
				scans[file.ID] = SensitiveResult{Status: "partial"}
			}
		}
		if _, err := s.documentScope(db, actor, id, LevelEdit); err != nil {
			return nil, err
		}
		latestConfig, err := governanceFor(db, []string{id})
		if err != nil {
			return nil, err
		}
		if latestConfig[id].Revision != config.Revision {
			return nil, ErrConflict
		}
	}
	for _, doc := range docs {
		notice := s.noticeFor(config, doc.Knowledge, marks[doc.ID], today)
		if !doc.Reviewable {
			notice.Review = nil
		}
		if scan {
			status, found := scans[doc.ID]
			if !found {
				status.Status = "failed"
			}
			notice.Sensitive = &status
		}
		if !edit && notice.Review != nil {
			notice.Review.Owner = ""
		}
		result[doc.ID] = notice
	}
	return result, nil
}

func (s *Service) changeMark(ctx context.Context, actor Actor, id, docID string, input markChange) error {
	if (input.Classification != nil) == input.Reviewed || input.Revision < 0 {
		return invalid("请选择一项文档操作")
	}
	return s.tx(ctx, func(db *gorm.DB) error {
		kb, err := s.documentScope(db, actor, id, LevelEdit)
		if err != nil {
			return err
		}
		lock := clause.Locking{Strength: "UPDATE"}
		var config Governance
		row := db.Clauses(lock).Where("kb_id=? AND tenant_id=?", id, kb.TenantID).Limit(1).Find(&config)
		if row.Error != nil {
			return row.Error
		}
		if row.RowsAffected == 0 || config.Revision != input.ConfigRevision {
			return ErrConflict
		}
		query := db.Model(&types.Knowledge{}).Clauses(lock).Where("id=? AND knowledge_base_id=? AND tenant_id=? AND parse_status<>?", docID, id, kb.TenantID, types.ParseStatusDeleting)
		today := types.BankDay(s.now())
		if input.Reviewed {
			predicate, args := types.ReaderDocumentSQL("", today)
			query = query.Where(predicate, args...).Where("parse_status=?", types.ParseStatusCompleted)
		}
		var doc types.Knowledge
		if err := query.Select("id, updated_at").Take(&doc).Error; err != nil {
			return err
		}
		if !doc.UpdatedAt.Equal(input.UpdatedAt) {
			return ErrConflict
		}
		mark := documentMark{KBID: id, DocumentID: docID, Revision: input.Revision + 1}
		fields, action := []string{"revision", "classification"}, "classification"
		if input.Reviewed {
			if !config.Review {
				return ErrConflict
			}
			fields, action, mark.ReviewedOn = []string{"revision", "reviewed_on", "reviewed_version"}, "periodic_review", today
			mark.ReviewedVersion = doc.UpdatedAt.UTC().Format(time.RFC3339Nano)
		} else {
			if !config.Classification {
				return ErrConflict
			}
			if *input.Classification != "" && !slices.Contains(s.labels, *input.Classification) {
				return invalid("请选择有效密级")
			}
			mark.Classification = input.Classification
		}
		var saved *gorm.DB
		if input.Revision == 0 {
			saved = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&mark)
		} else {
			saved = db.Model(&mark).Where("revision=?", input.Revision).Select(fields).Updates(&mark)
		}
		if saved.Error != nil {
			return saved.Error
		}
		if saved.RowsAffected != 1 {
			return ErrConflict
		}
		return s.recordDocument(db, id, docID, actor.UserID, action, input)
	})
}
