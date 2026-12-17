package bankspace

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PlazaDocument identifies the version the applicant actually picked. Title
// and file hash always come from the server, never the posted display text.
type PlazaDocument struct {
	ID        string    `json:"id" gorm:"column:knowledge_id"`
	Title     string    `json:"title"`
	Revision  int       `json:"revision" gorm:"column:document_revision"`
	UpdatedAt time.Time `json:"updated_at" gorm:"column:source_updated_at"`
}

const plazaItems = "bank_plaza_batch_items"
const plazaTitle = "COALESCE(NULLIF(k.title,''), NULLIF(k.file_name,''), k.id)"

// Approved versions are tied to the *current* grant. Removing and re-creating
// a plaza grant cannot revive any of its old batches.
const approvedVersion = `EXISTS (SELECT 1 FROM bank_plaza_batch_items p
 JOIN bank_kb_grants g ON g.id=p.grant_id AND g.kb_id=p.kb_id AND g.subject_type='plaza'
 WHERE p.kb_id=@knowledge_base_id AND g.owner_tenant_id=@tenant_id
 AND p.knowledge_id=@id AND p.document_revision=@document_revision
 AND p.file_hash=COALESCE(@file_hash,'')
 AND (p.source_updated_at=@updated_at OR (p.source_updated_at IS NULL AND @updated_at IS NULL)))`

func plazaEligible(db *gorm.DB, kb kbRow, day string) *gorm.DB {
	predicate, args := types.ReaderDocumentSQL("k.", day)
	return db.Table("knowledges k").Where("k.tenant_id=? AND k.knowledge_base_id=? AND k.deleted_at IS NULL AND k.parse_status=?", kb.TenantID, kb.ID, types.ParseStatusCompleted).
		Where(predicate, args...).Where("NOT " + plazaApproved("k."))
}

func plazaList(q *gorm.DB) ([]PlazaDocument, error) {
	docs := []PlazaDocument{}
	err := q.Select("k.id AS knowledge_id, " + plazaTitle + " AS title, k.document_revision, k.updated_at AS source_updated_at").
		Order("k.updated_at DESC, k.id").Find(&docs).Error
	return docs, err
}

func (s *Service) PlazaDocuments(ctx context.Context, actor Actor, kbID string) ([]PlazaDocument, error) {
	db := s.db.WithContext(ctx)
	_, kb, _, access, err := writeAccess(db, actor, kbID)
	if err != nil {
		return nil, err
	}
	if access.Level == LevelManage && !isDocumentLibrary(kb.Type) {
		return nil, invalid("广场按文档版本发布，请选择文档知识库")
	}
	if access.Level != LevelManage {
		return nil, ErrForbidden
	}
	return plazaList(plazaEligible(db, kb, types.BankDay(s.now())))
}

// The same validation at submission and decision prevents partial batches,
// and a changed or expired member forces an explicit correction.
func (s *Service) checkPlazaBatch(tx *gorm.DB, kb kbRow, docs []PlazaDocument, requestID string) error {
	if !isDocumentLibrary(kb.Type) {
		return invalid("仅文档知识库支持按批次发布")
	}
	if len(docs) == 0 {
		return invalid("请选择至少一篇已完成解析的有效文档")
	}
	picked := make(map[string]PlazaDocument, len(docs))
	ids := make([]string, 0, len(docs))
	for _, doc := range docs {
		if _, duplicate := picked[doc.ID]; duplicate || doc.ID == "" {
			return invalid("文档为空或重复，请重新选择")
		}
		picked[doc.ID] = doc
		ids = append(ids, doc.ID)
	}
	// Keep SQLite parameter counts bounded while retaining a single transaction.
	day := types.BankDay(s.now())
	for len(ids) > 0 {
		n := min(400, len(ids))
		chunk := ids[:n]
		ids = ids[n:]
		q := plazaEligible(tx, kb, day).Where("k.id IN ?", chunk).Clauses(clause.Locking{Strength: "SHARE"})
		current, err := plazaList(q)
		if err != nil {
			return err
		}
		stale := conflict("本批有文档变更、失效或已发布，请撤回或退回后重新选择")
		if len(current) != n {
			return stale
		}
		for _, doc := range current {
			choice := picked[doc.ID]
			if choice.Revision != doc.Revision || !choice.UpdatedAt.Equal(doc.UpdatedAt) {
				return stale
			}
		}
		if requestID != "" {
			// Copy timestamps directly: SQLite may retain a different UTC spelling.
			result := tx.Exec(`INSERT INTO bank_plaza_batch_items
              (request_id,kb_id,knowledge_id,document_revision,source_updated_at,file_hash,title)
              SELECT ?,k.knowledge_base_id,k.id,k.document_revision,k.updated_at,COALESCE(k.file_hash,''),`+plazaTitle+`
              FROM knowledges k WHERE k.knowledge_base_id=? AND k.tenant_id=? AND k.id IN ?`, requestID, kb.ID, kb.TenantID, chunk)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(n) {
				return stale
			}
		}
	}
	return nil
}

func batchItems(db *gorm.DB, id string) ([]PlazaDocument, error) {
	docs := []PlazaDocument{}
	err := db.Table(plazaItems).Select("knowledge_id, title, document_revision, source_updated_at").Where("request_id=?", id).Order("title, knowledge_id").Find(&docs).Error
	return docs, err
}

func (s *Service) approvePlazaBatch(tx *gorm.DB, kb kbRow, row requestRow, grantID string) error {
	docs, err := batchItems(tx, row.ID)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return conflict("旧申请没有文档清单，请退回后按批次重新提交")
	}
	if err := s.checkPlazaBatch(tx, kb, docs, ""); err != nil {
		return err
	}
	// Also match the file hash for replacements that kept the timestamp.
	updated := tx.Table(plazaItems).Where("request_id=? AND kb_id=? AND grant_id IS NULL", row.ID, kb.ID).
		Where("EXISTS (SELECT 1 FROM knowledges k WHERE k.id=bank_plaza_batch_items.knowledge_id AND COALESCE(k.file_hash,'')=bank_plaza_batch_items.file_hash)").
		Update("grant_id", grantID)
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != int64(len(docs)) {
		return conflict("本批文档已变更，请重新申请")
	}
	return nil
}
