package bankconnector

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type args struct {
	ID       string `json:"document_id"`
	Query    string `json:"query"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Revision int    `json:"expected_revision"`
	Page     int    `json:"page"`
	KB       string `json:"kb_id"`
}

func (input args) validDraftRef() bool {
	return canonical(input.ID) && input.Revision > 0 && input.Revision < 2147483647
}

type passage struct {
	ID      string `json:"document_id"`
	Title   string `json:"title"`
	ChunkID string `json:"chunk_id,omitempty"`
	Text    string `json:"text,omitempty"`
}
type draftWitness struct {
	DocumentID, GrantID string
	Revision            int
}

func (draftWitness) TableName() string { return "bank_connector_drafts" }

func (s *Store) call(ctx context.Context, c credential, tool string, a args) (any, error) {
	return s.auditedCall(ctx, c, tool, func(tx *gorm.DB) (any, error) {
		return s.callGrant(tx, c, tool, a)
	})
}

func (s *Store) callGrant(tx *gorm.DB, cred credential, tool string, input args) (any, error) {
	child, err := s.prove(tx, cred, tool, true)
	if err != nil {
		return nil, err
	}
	if input.KB != "" && input.KB != child.KBID {
		return nil, denied
	}
	var result any
	switch tool {
	case "list_published_documents", "search_published", "read_published_excerpt":
		actor := bankspace.Actor{TenantID: child.TenantID, UserID: child.UserID}
		filter, ferr := s.space.PublishedReaderFilterDB(tx, actor, child.KBID)
		if ferr != nil {
			return nil, ferr
		}
		if err := tx.Table("knowledge_bases").Select("tenant_id").Where("id=?", child.KBID).Row().Scan(&child.TenantID); err != nil {
			return nil, err
		}
		result, err = read(tx, child, sharedTool[tool], input, filter)
	case "list_knowledge_bases":
		lib := Library{KBID: child.KBID, Kind: child.ScopeKind}
		if err := tx.Table("knowledge_bases b").Where("b.id=?", child.KBID).
			Select("COALESCE(b.name,''), ("+sharedPersonalSQL+")").Row().Scan(&lib.Title, &lib.ReadOnly); err != nil {
			return nil, err
		}
		lib.ReadOnly = child.ScopeKind == "personal" && lib.ReadOnly
		if child.ConnectionID == nil {
			entry := map[string]any{"kb_id": lib.KBID, "title": lib.Title}
			if lib.ReadOnly {
				entry["read_only"] = true
			}
			result = []map[string]any{entry}
		} else {
			result = lib
		}
	case "list_documents", "grep_chunks", "read_document":
		result, err = read(tx, child, tool, input, nil)
	case "add_document", "update_document", "delete_document":
		result, err = write(tx, child, tool, input)
	default:
		return nil, denied
	}
	if err != nil {
		return nil, err
	}
	if _, err = s.prove(tx, cred, tool, false); err != nil {
		return nil, err
	}
	if err := event(tx, child.ID, tool); err != nil {
		return nil, err
	}
	return result, nil
}

// No object URLs, metadata blobs, original bytes, wiki or FAQ projections.
// Only enabled native files and explicitly published manual entries with at
// least one ready text chunk are eligible. Implied draft defaults never pass.
func read(tx *gorm.DB, g grant, tool string, a args, filter types.DocumentFilter) (any, error) {
	q := tx.Table("knowledges k").
		Scopes(types.CurrentDocuments("k.", types.Today())).
		Joins("JOIN chunks c ON c.tenant_id=k.tenant_id AND c.knowledge_base_id=k.knowledge_base_id AND c.knowledge_id=k.id AND c.deleted_at IS NULL AND c.is_enabled=TRUE AND c.index_status='ready' AND c.chunk_type='text'").
		Where("k.tenant_id=? AND k.knowledge_base_id=? AND k.deleted_at IS NULL AND k.parse_status='completed' AND k.enable_status='enabled'", g.TenantID, g.KBID).
		Where("(k.type='file' OR (k.type='manual' AND k.metadata ->> 'status'='publish'))")
	if filter != nil {
		sql, values := filter.SQL("k.")
		q = q.Where(sql, values...)
	}
	page := a.Page
	if page == 0 {
		page = 1
	}
	if page < 1 || page > 100 {
		return nil, invalid
	}
	fields := "k.id AS id, substr(k.title,1,200) AS title"
	switch tool {
	case "list_documents":
		q = q.Distinct(fields).Order("id").Limit(30).Offset((page - 1) * 30)
	case "read_document":
		if !canonical(a.ID) {
			return nil, invalid
		}
		q = q.Where("k.id=?", a.ID).Select(fields + ",c.id AS chunk_id,substr(c.content,1,4000) AS text").Order("c.chunk_index,c.id").Limit(5).Offset((page - 1) * 5)
	case "grep_chunks":
		if !bounded(a.Query, 120) {
			return nil, invalid
		}
		literal := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(a.Query)
		q = q.Where("LOWER(c.content) LIKE LOWER(?) ESCAPE '!'", "%"+literal+"%").Select(fields + ",c.id AS chunk_id,substr(c.content,1,1000) AS text").Order("k.id,c.chunk_index,c.id").Limit(15).Offset((page - 1) * 15)
	}
	var rows []passage
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 && tool == "read_document" {
		return nil, denied
	}
	if rows == nil {
		rows = []passage{}
	}
	return rows, nil
}

func write(tx *gorm.DB, g grant, tool string, a args) (any, error) {
	if tool != "delete_document" {
		if !bounded(a.Title, 120) || strings.ContainsAny(a.Title, "/\\<>:|?*") {
			return nil, invalid
		}
		a.Content = strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(a.Content, "\ufeff"), "\r\n", "\n"))
		if !validDraft(a.Content) {
			return nil, invalid
		}
	}
	draft := types.ManualKnowledgeStatusDraft
	if tool == "add_document" {
		row := types.Knowledge{ID: uuid.NewString(), TenantID: g.TenantID, KnowledgeBaseID: g.KBID, Title: a.Title, FileName: a.Title + ".md", Type: "manual", Source: "manual", FileType: "manual", Channel: "bank_connector", ParseStatus: draft, EnableStatus: "disabled"}
		if err := personal(tx, owner{g.TenantID, g.UserID}, g.KBID).Select("COALESCE(b.embedding_model_id,'')").Row().Scan(&row.EmbeddingModelID); err != nil {
			return nil, err
		}
		if err := row.SetManualMetadata(types.NewManualKnowledgeMetadata(a.Content, draft, 1)); err != nil {
			return nil, err
		}
		if err := tx.Create(&row).Error; err != nil {
			return nil, err
		}
		w := tx.Exec("INSERT INTO bank_connector_drafts(document_id,grant_id,revision,observed_at) SELECT id,?,1,updated_at FROM knowledges WHERE id=? AND tenant_id=? AND knowledge_base_id=?", g.ID, row.ID, g.TenantID, g.KBID)
		if w.Error != nil {
			return nil, w.Error
		}
		if w.RowsAffected != 1 {
			return nil, denied
		}
		return map[string]any{"document_id": row.ID, "revision": 1, "status": "draft"}, nil
	}
	if !a.validDraftRef() {
		return nil, invalid
	}
	var w draftWitness
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("document_id=? AND grant_id=? AND revision=?", a.ID, g.ID, a.Revision).Take(&w).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, denied
		}
		return nil, e
	}
	scope := func() *gorm.DB {
		return tx.Model(&types.Knowledge{}).Where("id=? AND tenant_id=? AND knowledge_base_id=? AND type='manual' AND source='manual' AND channel='bank_connector' AND updated_at=(SELECT a.observed_at FROM bank_connector_drafts a WHERE a.document_id=knowledges.id) AND parse_status='draft' AND enable_status='disabled' AND metadata ->> 'status'='draft' AND CAST(metadata ->> 'version' AS INTEGER)=? AND metadata ->> '_knowledge_transfer' IS NULL", a.ID, g.TenantID, g.KBID, a.Revision)
	}
	var change *gorm.DB
	if tool == "delete_document" {
		change = scope().Delete(&types.Knowledge{})
	} else {
		meta, e := types.NewManualKnowledgeMetadata(a.Content, draft, a.Revision+1).ToJSON()
		if e != nil {
			return nil, e
		}
		change = scope().Updates(map[string]any{"title": a.Title, "file_name": a.Title + ".md", "metadata": meta})
	}
	if change.Error != nil {
		return nil, change.Error
	}
	if change.RowsAffected != 1 {
		return nil, denied
	}
	op := tx.Model(&draftWitness{}).Where("document_id=? AND grant_id=? AND revision=?", a.ID, g.ID, a.Revision)
	if tool == "delete_document" {
		op = op.Delete(&draftWitness{})
	} else {
		op = op.Updates(map[string]any{"revision": a.Revision + 1, "observed_at": gorm.Expr("(SELECT k.updated_at FROM knowledges k WHERE k.id=bank_connector_drafts.document_id)")})
	}
	if op.Error != nil {
		return nil, op.Error
	}
	if op.RowsAffected != 1 {
		return nil, denied
	}
	if tool == "delete_document" {
		return map[string]any{"document_id": a.ID, "status": "deleted"}, nil
	}
	return map[string]any{"document_id": a.ID, "revision": a.Revision + 1, "status": "draft"}, nil
}

// sharedTool maps the read-only tools of a shared ("published") library onto
// the derived-text readers of personal libraries.
var sharedTool = map[string]string{
	"list_published_documents": "list_documents",
	"search_published":         "grep_chunks",
	"read_published_excerpt":   "read_document",
}

// validDraft accepts plain UTF-8 Markdown text up to 200 000 bytes: no
// control characters, links, images, embedded HTML or resource URLs.
func validDraft(content string) bool {
	if content == "" || len(content) > 200000 || !utf8.ValidString(content) {
		return false
	}
	for _, r := range content {
		if r < 0x20 && r != '\n' && r != '\t' {
			return false
		}
	}
	lower := strings.ToLower(content)
	for _, bad := range []string{"://", "](", "![", "<", "javascript:", "data:", "mailto:"} {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	return true
}
