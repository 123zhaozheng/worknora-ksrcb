package bankspace

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/document"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A change of library policy affects new files only. Each managed file has
// its own immutable feature snapshot, so turning a feature off cannot make
// queued or expired material visible.
type policyChange struct {
	Policy     types.DocumentPolicy `json:"policy"`
	Expected   types.DocumentPolicy `json:"expected"`
	Scan       bool                 `json:"scan"`
	Governance *Governance          `json:"governance,omitempty"`
}
type documentChange struct {
	Action   string `json:"action"`
	Revision int    `json:"revision"`
	From     string `json:"from"`
	Through  string `json:"through"`
	Term     string `json:"term"`
	Version  string `json:"version"`
	Number   string `json:"number"`
	Issuer   string `json:"issuer"`
	Previous string `json:"previous"`
	Comment  string `json:"comment"`
}

type controlledFile struct {
	DocumentSuggestion    string `json:"-"`
	ID                    string `json:"id"`
	Title                 string `json:"title"`
	ParseStatus           string `json:"parse_status"`
	types.DocumentControl `gorm:"embedded"`
}
type documentView struct {
	controlledFile
	Details    types.DocumentDetails `json:"details"`
	Suggestion *document.Suggestion  `json:"suggestion,omitempty"`
	MayReview  bool                  `json:"may_review"`
}
type documentPage struct {
	Paged[documentView]
	Today  string               `json:"today"`
	Policy types.DocumentPolicy `json:"policy"`
}
type documentEvent struct {
	ID         string
	KBID       string `gorm:"column:kb_id"`
	DocumentID string
	ActorID    string
	Action     string
	Snapshot   string
	CreatedAt  time.Time
}

func (documentEvent) TableName() string { return "document_control_events" }

func (s *Service) recordDocument(db *gorm.DB, kb, id, actor, action string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return db.Create(&documentEvent{uuid.NewString(), kb, id, actor, action, string(b), s.now().UTC()}).Error
}

func (s *Service) documentScope(db *gorm.DB, actor Actor, id string, level Level) (kbRow, error) {
	v, err := loadViewer(db, actor.UserID)
	if err != nil {
		return kbRow{}, err
	}
	if v.TenantID != actor.TenantID {
		return kbRow{}, ErrForbidden
	}
	kb, _, a, err := s.libraryFor(db, v, id)
	if err != nil {
		return kb, err
	}
	if !a.Level.AtLeast(level) {
		return kb, ErrForbidden
	}
	if kb.Type != "" && kb.Type != types.KnowledgeBaseTypeDocument {
		return kb, invalid("仅文档库支持此操作")
	}
	return kb, nil
}
func controlRows(db *gorm.DB, kb kbRow) *gorm.DB {
	return db.Table("knowledges").Where("knowledge_base_id=? AND tenant_id=? AND deleted_at IS NULL AND type IN ('file','file_url','url') AND parse_status<>'deleting'", kb.ID, kb.TenantID)
}

func policyOf(db *gorm.DB, kb kbRow) (types.DocumentPolicy, error) {
	var p struct{ DocumentPolicy types.DocumentPolicy }
	err := db.Table("knowledge_bases").Select("document_policy").Where("id=? AND tenant_id=? AND deleted_at IS NULL", kb.ID, kb.TenantID).Take(&p).Error
	return p.DocumentPolicy, err
}

func (s *Service) changePolicy(ctx context.Context, actor Actor, id string, in policyChange) (int64, error) {
	if !in.Policy.Valid() || in.Scan && in.Policy == 0 {
		return 0, invalid("请选择要启用的功能")
	}
	var count int64
	var scanKB kbRow
	err := s.tx(ctx, func(db *gorm.DB) error {
		kb, err := s.documentScope(db, actor, id, LevelManage)
		if err != nil {
			return err
		}
		res := db.Table("knowledge_bases").Where("id=? AND tenant_id=? AND document_policy=? AND deleted_at IS NULL", id, kb.TenantID, in.Expected).
			Updates(map[string]any{"document_policy": in.Policy, "updated_at": s.now().UTC()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		if in.Governance != nil {
			if err := saveGovernance(db, kb, *in.Governance); err != nil {
				return err
			}
		}
		if in.Scan {
			// Tag existing files atomically. Extraction happens after commit.
			scanKB = kb
			res = controlRows(db, kb).Where("document_state=''").Updates(map[string]any{
				"document_features": in.Policy.Features(), "document_state": types.DocSuggested,
				"document_revision": gorm.Expr("document_revision+1")})
			if res.Error != nil {
				return res.Error
			}
			count = res.RowsAffected
		}
		return s.recordDocument(db, id, "", actor.UserID, "policy", in)
	})
	if err == nil && count > 0 {
		s.enqueueScan(scanKB)
	}
	return count, err
}

func validDay(day string) bool {
	_, err := time.Parse(time.DateOnly, day)
	return err == nil && day >= "1900-01-01"
}

func (s *Service) listControlled(ctx context.Context, actor Actor, id, filter, q, asOf string, page int) (documentPage, error) {
	today := types.BankDay(s.now())
	out := documentPage{Today: today}
	db := s.db.WithContext(ctx)
	kb, err := s.documentScope(db, actor, id, LevelEdit)
	if err != nil {
		return out, err
	}
	out.Policy, err = policyOf(db, kb)
	if err != nil {
		return out, err
	}
	if page < 1 || page > 100000 {
		return out, invalid("页码无效")
	}
	query := controlRows(db, kb)
	if filter == "ordinary" {
		query = query.Where("document_state=''")
	} else {
		query = query.Where("document_state<>''")
	}
	if q = strings.TrimSpace(q); q != "" {
		key := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q))
		query = query.Where("LOWER(title) LIKE ? ESCAPE '!'", "%"+key+"%")
	}
	switch filter {
	case "all", "ordinary":
	case "pending":
		query = query.Where("document_state IN ('pending','suggested')")
	case "review":
		query = query.Where("document_state='review'")
	case "current", "expiring", "previous":
		day := today
		if asOf != "" {
			if !validDay(asOf) {
				return out, invalid("日期格式错误")
			}
			day = asOf
		}
		if filter == "previous" {
			query = query.Where("document_state='approved'")
			query = query.Where("replaced_on='' AND document_features IN (2,3,6,7)")
		} else {
			query = types.CurrentDocuments("", day)(query.Where("document_state IN ('approved','withdrawn')"))
			if filter == "expiring" {
				query = query.Where("valid_through<>'' AND valid_through<=? AND (replaced_on='' OR replaced_on>valid_through)", types.BankDay(s.now().AddDate(0, 0, 30)))
			}
		}
	default:
		return out, invalid("未知筛选条件")
	}
	if err = query.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var files []controlledFile
	err = query.Select("id,title,parse_status,document_state,document_features,document_revision,effective_from,valid_through,replaced_on,withdrawn_on,document_details,document_suggestion").
		Order("created_at DESC,id").Offset((page - 1) * 25).Limit(25).Find(&files).Error
	if err != nil {
		return out, err
	}
	out.Items = []documentView{}
	needsScan := false
	for _, file := range files {
		d := file.DocumentDetails
		row := documentView{controlledFile: file, Details: d, MayReview: file.DocumentState == types.DocReview && actor.UserID != d.SubmittedBy && actor.UserID != d.UploadedBy}
		if (file.DocumentState == types.DocSuggested || file.DocumentState == types.DocPending) && file.ParseStatus == types.ParseStatusCompleted {
			row.Suggestion = file.cachedSuggestion()
			if row.Suggestion == nil {
				needsScan = true
			}
		}
		out.Items = append(out.Items, row)
	}
	if needsScan {
		s.enqueueScan(kb)
	}
	return out, nil
}

// Inspect all parsed text in source order, including appendices. Bounded
// reads keep the review page cheap even for very large scans.
func fileText(db *gorm.DB, kb kbRow, id string) (string, bool, error) {
	rows, err := db.Table("chunks").Select("content").Where("tenant_id=? AND knowledge_base_id=? AND knowledge_id=? AND deleted_at IS NULL AND chunk_type='text'", kb.TenantID, kb.ID, id).
		Order("chunk_index,id").Rows()
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	var text strings.Builder
	for rows.Next() {
		var part string
		if err = rows.Scan(&part); err != nil {
			return "", false, err
		}
		if text.Len()+len(part)+1 > document.MaxTextBytes {
			return "", true, nil
		}
		text.WriteString(part)
		text.WriteByte('\n')
	}
	return text.String(), false, rows.Err()
}
func (s *Service) inspectFile(ctx context.Context, actor Actor, kbid, id string) (gin.H, error) {
	db := s.db.WithContext(ctx)
	kb, err := s.documentScope(db, actor, kbid, LevelEdit)
	if err != nil {
		return nil, err
	}
	var file controlledFile
	if err = controlRows(db, kb).Where("id=?", id).Take(&file).Error; err != nil {
		return nil, err
	}
	text, suggestion, err := inspectText(db, kb, file)
	if err != nil {
		return nil, err
	}
	var events []struct {
		Action string    `json:"action"`
		Name   string    `json:"name"`
		At     time.Time `json:"at"`
	}
	if err = db.Table("document_control_events e").Joins("LEFT JOIN users u ON u.id=e.actor_id").
		Where("e.kb_id=? AND e.document_id=?", kbid, id).Select("e.action,u.username AS name,e.created_at AS at").Order("e.created_at DESC").Limit(20).Scan(&events).Error; err != nil {
		return nil, err
	}
	var related []controlledFile
	d := file.DocumentDetails
	if d.Previous != "" || d.Next != "" {
		if err = controlRows(db, kb).Select("id,title,document_details,effective_from").Where("id IN ?", []string{d.Previous, d.Next}).Find(&related).Error; err != nil {
			return nil, err
		}
	}
	links := make([]gin.H, 0, len(related))
	for _, v := range related {
		links = append(links, gin.H{"id": v.ID, "title": v.Title, "version": v.DocumentDetails.Version, "from": v.EffectiveFrom})
	}
	return gin.H{"suggestion": suggestion, "text": text, "events": events, "related": links}, nil
}

func mayEditDocument(file *controlledFile, actor string) bool {
	return actor != file.DocumentDetails.UploadedBy && actor != file.DocumentDetails.SubmittedBy
}
func validateChange(file *controlledFile, in documentChange, today string) error {
	features := file.DocumentFeatures
	d := &file.DocumentDetails
	d.Number = strings.TrimSpace(in.Number)
	d.Issuer = strings.TrimSpace(in.Issuer)
	if features.Has(types.ManageDates) {
		if in.From != "" && !validDay(in.From) {
			return invalid("请输入正确的生效日期")
		}
		switch in.Term {
		case "fixed":
			if !validDay(in.Through) || in.Through < in.From {
				return invalid("失效日期不能早于生效日期")
			}
			file.ValidThrough = in.Through
		case "long", "unknown":
			file.ValidThrough = ""
		default:
			return invalid("请明确选择有效期类型")
		}
		d.Term = in.Term
		file.EffectiveFrom = in.From
	}
	if features.Has(types.ManageVersions) {
		d.Version = strings.TrimSpace(in.Version)
		d.Previous = strings.TrimSpace(in.Previous)
		if d.Version == "" {
			return invalid("请输入版本名称")
		}
		if d.Previous == file.ID {
			return invalid("不能替代当前文件自身")
		}
		if file.EffectiveFrom == "" && file.ValidThrough != "" && file.ValidThrough < today {
			return invalid("请为历史版本补充生效日期")
		}
	}
	return nil
}
func (s *Service) saveControlled(db *gorm.DB, kb kbRow, file controlledFile, actor, action string) error {
	b, err := json.Marshal(file.DocumentDetails)
	if err != nil {
		return err
	}
	cols := map[string]any{
		"document_features": file.DocumentFeatures, "document_state": file.DocumentState, "effective_from": file.EffectiveFrom,
		"valid_through": file.ValidThrough, "replaced_on": file.ReplacedOn, "withdrawn_on": file.WithdrawnOn, "document_details": string(b), "document_revision": file.DocumentRevision + 1}
	if file.DocumentState == "" {
		cols["document_suggestion"] = nil
	}
	r := controlRows(db, kb).Where("id=? AND document_revision=?", file.ID, file.DocumentRevision).Updates(cols)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrConflict
	}
	file.DocumentRevision++
	return s.recordDocument(db, kb.ID, file.ID, actor, action, documentView{controlledFile: file, Details: file.DocumentDetails})
}

func (s *Service) publishDocument(db *gorm.DB, kb kbRow, file *controlledFile, actor string) error {
	d := &file.DocumentDetails
	if file.DocumentFeatures.Has(types.ManageVersions) && file.EffectiveFrom == "" {
		file.EffectiveFrom = types.BankDay(s.now())
		if file.ValidThrough != "" && file.ValidThrough < file.EffectiveFrom {
			return invalid("请退回并补充历史版本的生效日期")
		}
	}
	file.DocumentState = types.DocApproved
	d.Series = file.ID
	if d.Previous == "" {
		return nil
	}
	var old controlledFile
	err := controlRows(db, kb).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", d.Previous).Take(&old).Error
	if err != nil {
		return err
	}
	if old.DocumentState != types.DocApproved || !old.DocumentFeatures.Has(types.ManageVersions) || old.ReplacedOn != "" || old.DocumentDetails.Next != "" {
		return invalid("旧版已变更，请重新选择可替代的版本")
	}
	if file.EffectiveFrom < old.EffectiveFrom || file.EffectiveFrom == "" {
		return invalid("新版生效日不能早于旧版")
	}
	if d.Version == old.DocumentDetails.Version {
		return invalid("新旧版本名称不能相同")
	}
	d.Series = old.DocumentDetails.Series
	old.DocumentDetails.Next = file.ID
	old.ReplacedOn = file.EffectiveFrom
	return s.saveControlled(db, kb, old, actor, "replace")
}

func (s *Service) changeDocument(ctx context.Context, actor Actor, kbid, id string, in documentChange) error {
	for _, v := range []string{in.Version, in.Issuer, in.Number, in.Previous, in.Comment} {
		if utf8.RuneCountInString(v) > 200 {
			return invalid("输入内容超过 200 字")
		}
	}
	return s.tx(ctx, func(db *gorm.DB) error {
		kb, err := s.documentScope(db, actor, kbid, LevelEdit)
		if err != nil {
			return err
		}
		var file controlledFile
		if err = controlRows(db, kb).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&file).Error; err != nil {
			return err
		}
		if file.DocumentRevision != in.Revision {
			return ErrConflict
		}
		d := &file.DocumentDetails
		switch in.Action {
		case "manage":
			if file.DocumentState != "" {
				return ErrConflict
			}
			p, err := policyOf(db, kb)
			if err != nil {
				return err
			}
			if p.Features() == 0 {
				return invalid("请先开启文档管理")
			}
			file.DocumentState = types.DocSuggested
			file.DocumentFeatures = p.Features()
		case "ignore":
			if file.DocumentState != types.DocSuggested {
				return ErrConflict
			}
			file.DocumentControl = types.DocumentControl{DocumentRevision: file.DocumentRevision, DocumentDetails: types.DocumentDetails{UploadedBy: d.UploadedBy}}
		case "confirm":
			if file.DocumentState != types.DocSuggested && file.DocumentState != types.DocPending {
				return ErrConflict
			}
			if file.ParseStatus != types.ParseStatusCompleted {
				return invalid("请等待文件解析完成")
			}
			if err = validateChange(&file, in, types.BankDay(s.now())); err != nil {
				return err
			}
			d.SubmittedBy = actor.UserID
			d.Comment = ""
			if file.DocumentFeatures.Has(types.RequireReview) {
				file.DocumentState = types.DocReview
			} else if err = s.publishDocument(db, kb, &file, actor.UserID); err != nil {
				return err
			}
		case "approve", "reject":
			if file.DocumentState != types.DocReview {
				return ErrConflict
			}
			if !mayEditDocument(&file, actor.UserID) {
				return forbidden("上传人和提交人不能复核本人文件")
			}
			if in.Action == "reject" {
				d.Comment = strings.TrimSpace(in.Comment)
				if d.Comment == "" {
					return invalid("请填写退回原因")
				}
				file.DocumentState = types.DocPending
			} else {
				if file.ParseStatus != types.ParseStatusCompleted {
					return invalid("请等待文件解析完成")
				}
				d.ReviewedBy = actor.UserID
				if err = s.publishDocument(db, kb, &file, actor.UserID); err != nil {
					return err
				}
			}
		case "withdraw":
			if file.DocumentState != types.DocApproved || file.ReplacedOn != "" {
				return ErrConflict
			}
			if _, err = s.documentScope(db, actor, kbid, LevelManage); err != nil {
				return err
			}
			d.Comment = strings.TrimSpace(in.Comment)
			if d.Comment == "" {
				return invalid("请填写废止原因")
			}
			file.DocumentState = types.DocWithdrawn
			file.WithdrawnOn = types.BankDay(s.now())
		default:
			return invalid("不支持的操作")
		}
		return s.saveControlled(db, kb, file, actor.UserID, in.Action)
	})
}

func (s *Service) registerDocuments(g *gin.RouterGroup) {
	s.registerGovernance(g.Group("/libraries/:kb_id/governance"))
	g.GET("/document-tasks", func(c *gin.Context) {
		data, err := s.documentTasks(c.Request.Context(), actorOf(c))
		reply(c, data, err)
	})
	r := g.Group("/libraries/:kb_id/documents")
	r.PUT("/policy", func(c *gin.Context) {
		var in policyChange
		if !bind(c, &in) {
			return
		}
		n, err := s.changePolicy(c.Request.Context(), actorOf(c), c.Param("kb_id"), in)
		reply(c, gin.H{"queued": n}, err)
	})
	r.GET("", func(c *gin.Context) {
		data, err := s.listControlled(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.DefaultQuery("filter", "all"), c.Query("q"), c.Query("day"), atoi(c.DefaultQuery("page", "1")))
		reply(c, data, err)
	})
	r.GET("/:doc", func(c *gin.Context) {
		data, err := s.inspectFile(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.Param("doc"))
		reply(c, data, err)
	})
	r.POST("/:doc", func(c *gin.Context) {
		var in documentChange
		if !bind(c, &in) {
			return
		}
		err := s.changeDocument(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.Param("doc"), in)
		reply(c, gin.H{}, err)
	})
}
