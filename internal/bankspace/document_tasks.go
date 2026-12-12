package bankspace

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// Counts are scoped to editable libraries. Submitted files are only tasks
// for someone who can actually approve them.
type documentTasks struct {
	KBID     string `gorm:"column:knowledge_base_id" json:"kb_id"`
	Name     string `json:"name"`
	Pending  int64  `json:"pending"`
	Review   int64  `json:"review"`
	Expiring int64  `json:"expiring"`
}

func (s *Service) documentTasks(ctx context.Context, actor Actor) ([]documentTasks, error) {
	db, viewer, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	visible, access, err := s.visible(db, viewer)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	ids := []string{}
	for _, e := range visible {
		if (e.kb.Type == "" || e.kb.Type == types.KnowledgeBaseTypeDocument) && access.access(e.kb).Level.AtLeast(LevelEdit) {
			names[e.kb.ID] = e.kb.Name
			ids = append(ids, e.kb.ID)
		}
	}
	out := []documentTasks{}
	if len(ids) == 0 {
		return out, nil
	}
	now := s.now()
	today, limit := types.BankDay(now), types.BankDay(now.AddDate(0, 0, 30))
	details := "k.document_details"
	if db.Dialector.Name() == "postgres" {
		details = "CAST(k.document_details AS json)"
	}
	canReview := "COALESCE(" + details + " ->> 'uploaded_by','')<>? AND COALESCE(" + details + " ->> 'submitted_by','')<>?"
	cols := "k.knowledge_base_id, SUM(CASE WHEN k.document_state IN ('pending','suggested') THEN 1 ELSE 0 END) AS pending," +
		"SUM(CASE WHEN k.document_state='review' AND " + canReview + " THEN 1 ELSE 0 END) AS review," +
		"SUM(CASE WHEN k.document_state='approved' THEN 1 ELSE 0 END) AS expiring"
	var rows []documentTasks
	err = db.Table("knowledges k").Select(cols, actor.UserID, actor.UserID).
		Joins("JOIN knowledge_bases b ON b.id=k.knowledge_base_id AND b.tenant_id=k.tenant_id AND b.deleted_at IS NULL").
		Where("k.knowledge_base_id IN ? AND k.deleted_at IS NULL AND k.parse_status=? AND k.type IN ('file','file_url','url')", ids, types.ParseStatusCompleted).
		Where("k.document_state IN ('pending','suggested','review') OR (k.document_state='approved' AND k.effective_from<=? AND k.valid_through BETWEEN ? AND ? AND (k.replaced_on='' OR k.replaced_on>k.valid_through))", today, today, limit).
		Group("k.knowledge_base_id").Order("review DESC,expiring DESC,pending DESC,k.knowledge_base_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		row.Name = names[row.KBID]
		if row.Pending+row.Review+row.Expiring > 0 {
			out = append(out, row)
		}
	}
	return out, nil
}
