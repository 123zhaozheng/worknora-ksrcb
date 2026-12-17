package bankspace

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Spaces of contract §1.1.
const (
	SpacePersonal   = "personal"
	SpaceDepartment = "department"
	SpacePlaza      = "plaza"
)

type Owner struct {
	UserID         string `json:"user_id,omitempty"`
	Name           string `json:"name"`
	DepartmentName string `json:"department_name,omitempty"`
}

type ShareState struct {
	GrantCount int    `json:"grant_count"`
	Department string `json:"department"`
	Plaza      string `json:"plaza"`
}

type LibrarySummary struct {
	KBID          string     `json:"kb_id"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Type          string     `json:"type"`
	Space         string     `json:"space"`
	Owner         Owner      `json:"owner"`
	DocumentCount int64      `json:"document_count"`
	UpdatedAt     time.Time  `json:"updated_at"`
	MyLevel       Level      `json:"my_level"`
	Watermark     bool       `json:"watermark"`
	Classified    bool       `json:"classified,omitempty"`
	ReviewEnabled bool       `json:"review_enabled,omitempty"`
	Category      string     `json:"category,omitempty"`
	ShareState    ShareState `json:"share_state"`

	popularity int
}

type Section struct {
	Total int              `json:"total"`
	Items []LibrarySummary `json:"items"`
}

type DepartmentSection struct {
	Total      int              `json:"total"`
	Items      []LibrarySummary `json:"items"`
	Department *Dept            `json:"department"`
}

type Overview struct {
	Personal   Section           `json:"personal"`
	Department DepartmentSection `json:"department"`
	Plaza      Section           `json:"plaza"`
	Recent     []LibrarySummary  `json:"recent"`
}

type Paged[T any] struct {
	Total int64 `json:"total"`
	Items []T   `json:"items"`
}

type MyAccess struct {
	Level       Level    `json:"level"`
	Watermark   bool     `json:"watermark"`
	CanPreview  bool     `json:"can_preview"`
	CanDownload bool     `json:"can_download"`
	CanPrint    bool     `json:"can_print"`
	Output      bool     `json:"output,omitempty"`
	ParsedOnly  bool     `json:"parsed_only,omitempty"`
	Notices     bool     `json:"notices,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	CanEdit     bool     `json:"can_edit"`
	CanManage   bool     `json:"can_manage"`
	CanGovern   bool     `json:"can_govern,omitempty"`
	NativeOnly  bool     `json:"native_only,omitempty"`
	HasManaged  bool     `json:"has_managed,omitempty"`
}

// homeDepartment is the department page's department: the member department,
// or else the first administered department.
func (d *decision) homeDepartment() *Dept {
	if d.v.Dept != nil {
		return d.v.Dept
	}
	if len(d.v.Admin) > 0 {
		x := d.v.Admin[0].Dept
		return &x
	}
	return nil
}

func (d *decision) hasGrant(kb string, kinds ...string) (grantRow, bool) {
	for _, g := range d.grants[kb] {
		for _, k := range kinds {
			if g.SubjectType == k {
				return g, true
			}
		}
	}
	return grantRow{}, false
}

func (d *decision) inSpace(kb kbRow, space string) bool {
	switch space {
	case SpacePersonal:
		_, shared := d.hasGrant(kb.ID, SubjectUser, SubjectGroup)
		return kb.TenantID == d.v.TenantID || shared
	case SpaceDepartment:
		if dept, ok := d.depts[kb.TenantID]; ok && ((d.v.Dept != nil && d.v.Dept.ID == dept.ID) || d.v.administers(dept.ID)) {
			return true
		}
		_, shared := d.hasGrant(kb.ID, SubjectDepartment)
		return shared
	case SpacePlaza:
		_, published := d.hasGrant(kb.ID, SubjectPlaza)
		return published
	}
	return false
}

// naturalSpace names where a library is reached from when no list context exists.
func (d *decision) naturalSpace(kb kbRow) string {
	if _, ok := d.depts[kb.TenantID]; ok {
		return SpaceDepartment
	}
	for _, s := range []string{SpacePersonal, SpaceDepartment, SpacePlaza} {
		if d.inSpace(kb, s) {
			return s
		}
	}
	return SpacePersonal
}

// summaries projects libraries into LibrarySummary with batched lookups.
func (s *Service) summaries(db *gorm.DB, d *decision, kbs []kbRow, space func(kbRow) string) ([]LibrarySummary, error) {
	out := make([]LibrarySummary, 0, len(kbs))
	if len(kbs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(kbs))
	var editable []string
	tenants := []uint64{}
	for _, kb := range kbs {
		ids = append(ids, kb.ID)
		if d.access(kb).Level.AtLeast(LevelEdit) {
			editable = append(editable, kb.ID)
		}
		tenants = append(tenants, kb.TenantID)
	}
	var owners []struct {
		ID             string
		Username       string
		TenantID       uint64
		DepartmentName *string
	}
	if err := db.Table("users u").Joins("LEFT JOIN bank_members m ON m.user_id=u.id").Joins("LEFT JOIN bank_departments d ON d.id=m.department_id").
		Where("u.tenant_id IN ? AND u.deleted_at IS NULL", tenants).Select("u.id, u.username, u.tenant_id, d.name AS department_name").
		Order("u.created_at").Scan(&owners).Error; err != nil {
		return nil, err
	}
	ownerOf := map[uint64]Owner{}
	for _, o := range owners {
		if _, seen := ownerOf[o.TenantID]; seen {
			continue
		}
		x := Owner{UserID: o.ID, Name: o.Username}
		if o.DepartmentName != nil {
			x.DepartmentName = *o.DepartmentName
		}
		ownerOf[o.TenantID] = x
	}
	counts, err := documentCounts(db, ids, editable, types.BankDay(s.now()), plazaFilter{ids: d.plazaRestricted(LevelSearchOnly)})
	if err != nil {
		return nil, err
	}
	configs, err := governanceFor(db, ids)
	if err != nil {
		return nil, err
	}
	var grants []struct {
		KBID        string `gorm:"column:kb_id"`
		SubjectType string
		Category    *string
	}
	if err := db.Table("bank_kb_grants").Where("kb_id IN ?", ids).Select("kb_id, subject_type, category").Scan(&grants).Error; err != nil {
		return nil, err
	}
	var pending []struct {
		KBID string `gorm:"column:kb_id"`
		Kind string
	}
	if err := db.Table("bank_share_requests").Where("status=? AND kb_id IN ?", StatusPending, ids).Select("kb_id, kind").Scan(&pending).Error; err != nil {
		return nil, err
	}
	states := map[string]*ShareState{}
	categories := map[string]string{}
	popularity := map[string]int{}
	state := func(id string) *ShareState {
		if states[id] == nil {
			states[id] = &ShareState{Department: "none", Plaza: "none"}
		}
		return states[id]
	}
	for _, p := range pending {
		if p.Kind == KindDepartmentShare {
			state(p.KBID).Department = "pending"
		} else if p.Kind == KindPlazaPublish {
			state(p.KBID).Plaza = "pending"
		}
	}
	for _, g := range grants {
		st := state(g.KBID)
		popularity[g.KBID]++
		switch g.SubjectType {
		case SubjectUser, SubjectGroup:
			st.GrantCount++
		case SubjectDepartment:
			st.Department = "shared"
		case SubjectPlaza:
			if st.Plaza != "pending" {
				st.Plaza = "published"
			}
			if g.Category != nil {
				categories[g.KBID] = *g.Category
			}
		}
	}
	for _, kb := range kbs {
		a := d.access(kb)
		owner, ok := ownerOf[kb.TenantID]
		if dept, isDept := d.depts[kb.TenantID]; isDept {
			owner = Owner{Name: dept.Name, DepartmentName: dept.Name}
		} else if !ok {
			owner = Owner{Name: "—"}
		}
		config := configs[kb.ID]
		out = append(out, LibrarySummary{
			KBID: kb.ID, Name: kb.Name, Description: kb.Description, Type: libraryType(kb.Type), Space: space(kb),
			Owner: owner, DocumentCount: counts[kb.ID], UpdatedAt: kb.UpdatedAt, MyLevel: a.Level, Watermark: a.Watermark || config.forceWatermark(),
			Classified: config.Classification, ReviewEnabled: config.Review && a.Level.AtLeast(LevelEdit),
			Category: categories[kb.ID], ShareState: *state(kb.ID), popularity: popularity[kb.ID],
		})
	}
	return out, nil
}

func libraryType(t string) string {
	if t == types.KnowledgeBaseTypeFAQ {
		return "faq"
	}
	return "document"
}

func documentCounts(db *gorm.DB, ids, editable []string, day string, filter plazaFilter) (map[string]int64, error) {
	var rows []struct {
		KnowledgeBaseID string
		N               int64
	}
	out := map[string]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	predicate, args := types.ReaderDocumentSQL("", day)
	if len(editable) > 0 {
		predicate = "(" + predicate + " OR knowledge_base_id IN ?)"
		args = append(args, editable)
	}
	if err := filter.apply(db.Table("knowledges"), "knowledges.").Where("knowledge_base_id IN ? AND deleted_at IS NULL AND parse_status <> ?", ids, types.ParseStatusDeleting).
		Where(predicate, args...).
		Select("knowledge_base_id, COUNT(*) AS n").Group("knowledge_base_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.KnowledgeBaseID] = r.N
	}
	return out, nil
}

func sortSummaries(items []LibrarySummary, by string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch by {
		case "name":
			if a.Name != b.Name {
				return a.Name < b.Name
			}
		case "popular":
			if a.popularity != b.popularity {
				return a.popularity > b.popularity
			}
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			return a.UpdatedAt.After(b.UpdatedAt)
		}
		return a.KBID < b.KBID
	})
}

func (s *Service) session(ctx context.Context, actor Actor) (*gorm.DB, *viewer, error) {
	db := s.db.WithContext(ctx)
	v, err := loadViewer(db, actor.UserID)
	if err != nil {
		return nil, nil, err
	}
	if v.TenantID != actor.TenantID {
		return nil, nil, ErrForbidden
	}
	return db, v, nil
}

// Overview answers GET /libraries/overview.
func (s *Service) Overview(ctx context.Context, actor Actor) (*Overview, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	entries, d, err := s.visible(db, v)
	if err != nil {
		return nil, err
	}
	kbs := make([]kbRow, 0, len(entries))
	for _, e := range entries {
		kbs = append(kbs, e.kb)
	}
	all, err := s.summaries(db, d, kbs, d.naturalSpace)
	if err != nil {
		return nil, err
	}
	sortSummaries(all, "updated")
	byID := map[string]kbRow{}
	for _, kb := range kbs {
		byID[kb.ID] = kb
	}
	section := func(space string) (int, []LibrarySummary) {
		items := []LibrarySummary{}
		total := 0
		for _, x := range all {
			if d.inSpace(byID[x.KBID], space) {
				total++
				if len(items) < 5 {
					x.Space = space
					items = append(items, x)
				}
			}
		}
		return total, items
	}
	out := &Overview{}
	out.Personal.Total, out.Personal.Items = section(SpacePersonal)
	out.Department.Total, out.Department.Items = section(SpaceDepartment)
	out.Department.Department = d.homeDepartment()
	out.Plaza.Total, out.Plaza.Items = section(SpacePlaza)
	out.Recent = all
	if len(out.Recent) > 6 {
		out.Recent = out.Recent[:6]
	}
	return out, nil
}

// ListQuery is GET /libraries.
type ListQuery struct {
	Space    string
	Q        string
	Category string
	Sort     string
	Page     int
	PageSize int
}

// Libraries answers GET /libraries.
func (s *Service) Libraries(ctx context.Context, actor Actor, q ListQuery) (*Paged[LibrarySummary], error) {
	switch q.Space {
	case SpacePersonal, SpaceDepartment, SpacePlaza:
	default:
		return nil, invalid("space 必须为 personal、department 或 plaza")
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 24
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	entries, d, err := s.visible(db, v)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q.Q))
	kbs := []kbRow{}
	for _, e := range entries {
		if !d.inSpace(e.kb, q.Space) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(e.kb.Name+"\n"+e.kb.Description), needle) {
			continue
		}
		kbs = append(kbs, e.kb)
	}
	items, err := s.summaries(db, d, kbs, func(kbRow) string { return q.Space })
	if err != nil {
		return nil, err
	}
	if c := strings.TrimSpace(q.Category); c != "" {
		filtered := items[:0]
		for _, x := range items {
			if x.Category == c {
				filtered = append(filtered, x)
			}
		}
		items = filtered
	}
	sortSummaries(items, q.Sort)
	total := len(items)
	start := (q.Page - 1) * q.PageSize
	if start > total {
		start = total
	}
	end := start + q.PageSize
	if end > total {
		end = total
	}
	return &Paged[LibrarySummary]{Total: int64(total), Items: append([]LibrarySummary{}, items[start:end]...)}, nil
}

// libraryFor resolves one library and the caller's access to it.
func (s *Service) libraryFor(db *gorm.DB, v *viewer, kbID string) (kbRow, *decision, Access, error) {
	kb, err := loadKB(db, kbID)
	if err != nil {
		return kb, nil, Access{}, err
	}
	d, err := newDecision(db, v, []string{kb.ID})
	if err != nil {
		return kb, nil, Access{}, err
	}
	return kb, d, d.access(kb), nil
}

func (s *Service) nativeReadRole(ctx context.Context, actor Actor, id string) types.OrgMemberRole {
	viewer, web := WebActor(ctx)
	if !web || viewer != actor || s.shares == nil {
		return ""
	}
	role, shared, err := s.shares.CheckTenantKBPermission(ctx, id, actor.TenantID, types.CallerFromContext(ctx).Role)
	if err != nil || !shared || !role.HasPermission(types.OrgRoleViewer) {
		return ""
	}
	return role
}

func (s *Service) MyAccess(ctx context.Context, actor Actor, kbID string) (*MyAccess, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	kb, _, a, err := s.libraryFor(db, v, kbID)
	if err != nil {
		return nil, err
	}
	nativeOnly := a.Level == LevelNone
	if nativeOnly {
		role := s.nativeReadRole(ctx, actor, kbID)
		if role == "" {
			return nil, ErrForbidden
		}
		a.Level = LevelRead
		if role.HasPermission(types.OrgRoleEditor) {
			a.Level = LevelEdit
		}
	}
	var hasManaged bool
	if !nativeOnly && a.Level.AtLeast(LevelEdit) {
		if err := db.Raw("SELECT EXISTS(SELECT 1 FROM knowledges WHERE knowledge_base_id=? AND deleted_at IS NULL AND document_state<>'')", kbID).Scan(&hasManaged).Error; err != nil {
			return nil, err
		}
	}
	configs, err := governanceFor(db, []string{kbID})
	if err != nil {
		return nil, err
	}
	config := configs[kbID]
	out := &MyAccess{
		Level: a.Level, HasManaged: hasManaged, NativeOnly: nativeOnly,
		Watermark:   a.Watermark || config.forceWatermark(),
		CanPreview:  a.Level.AtLeast(LevelRead),
		CanGovern:   a.Level == LevelManage && (kb.Type == "" || kb.Type == types.KnowledgeBaseTypeDocument),
		CanDownload: a.Level.AtLeast(LevelDownload) && !config.blocksDownload(a.Level),
		CanEdit:     a.Level.AtLeast(LevelEdit), CanManage: a.Level == LevelManage,
		CanPrint: a.Level.AtLeast(LevelRead) && !config.blocksPrint(a.Level),
		Output:   config.Output, ParsedOnly: config.blocksDownload(a.Level),
		Notices: config.Classification || config.Review || (config.Sensitive && !nativeOnly && a.Level.AtLeast(LevelEdit)),
	}
	if config.Classification {
		out.Labels = s.labels
	}
	if caller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok && out.CanDownload {
		out.CanDownload = caller.Role.HasPermission(types.TenantRoleContributor)
		if out.CanDownload && a.Level == LevelDownload {
			out.CanDownload = s.nativeReadRole(ctx, actor, kbID).HasPermission(types.OrgRoleEditor)
		}
	}
	return out, nil
}

type departmentTarget struct {
	ID       string
	Name     string
	Enabled  bool
	TenantID *uint64
}

func loadDepartment(db *gorm.DB, id string) (departmentTarget, error) {
	var d departmentTarget
	r := db.Table("bank_departments").Select("id, name, enabled, tenant_id").Where("id=?", id).Take(&d)
	if errors.Is(r.Error, gorm.ErrRecordNotFound) {
		return d, ErrNotFound
	}
	return d, r.Error
}

// CreateDepartmentLibrary answers POST /libraries/department: a native
// document library in the department space tenant (created on first use),
// automatically granted to the department at department_default_level.
func (s *Service) CreateDepartmentLibrary(ctx context.Context, actor Actor, departmentID, name, description string) (string, error) {
	return s.createDepartmentLibrary(ctx, actor, departmentID, name, description, 0)
}

func (s *Service) createDepartmentLibrary(ctx context.Context, actor Actor, departmentID, name, description string, policy int) (string, error) {
	if !types.DocumentPolicy(policy).Valid() {
		return "", invalid("文档管理设置无效")
	}
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" || utf8.RuneCountInString(name) > 80 || utf8.RuneCountInString(description) > 500 {
		return "", invalid("知识库名称须为 1 至 80 个字符，简介不超过 500 字")
	}
	if s.native == nil || s.enrollment == nil {
		return "", ErrUnavailable
	}
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return "", err
	}
	if departmentID == "" {
		if v.Dept != nil && v.administers(v.Dept.ID) {
			departmentID = v.Dept.ID
		} else if len(v.Admin) > 0 {
			departmentID = v.Admin[0].ID
		}
	}
	if departmentID == "" || !v.administers(departmentID) {
		return "", forbidden("仅部门管理员可以创建部门知识库")
	}
	enroll := s.enrollment(ctx)
	if enroll == nil || enroll.CreatePartition == nil {
		return "", ErrUnavailable
	}
	var tenantID uint64
	// Step 1: the department space tenant, created lazily with native provisioning.
	err = s.tx(ctx, func(tx *gorm.DB) error {
		dept, err := loadDepartment(tx, departmentID)
		if err != nil {
			return err
		}
		if !dept.Enabled {
			return invalid("部门已停用")
		}
		if dept.TenantID != nil && *dept.TenantID != 0 {
			tenantID = *dept.TenantID
			return nil
		}
		tid, err := enroll.CreatePartition(ctx, tx, dept.Name+"·部门空间")
		if err != nil {
			return err
		}
		if tid == 0 {
			return ErrUnavailable
		}
		x := tx.Exec("UPDATE bank_departments SET tenant_id=? WHERE id=? AND tenant_id IS NULL", tid, dept.ID)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return ErrConflict
		}
		tenantID = tid
		return nil
	})
	if err != nil {
		return "", err
	}
	// Step 2: native defaults and validation, scoped to the department tenant.
	var tenant types.Tenant
	if err := db.Where("id=?", tenantID).Take(&tenant).Error; err != nil {
		return "", err
	}
	nctx := context.WithValue(types.WithExecutionTenant(ctx, tenantID), types.TenantInfoContextKey, &tenant)
	kb := types.KnowledgeBase{ID: uuid.NewString(), Name: name, Description: description, Type: types.KnowledgeBaseTypeDocument, DocumentPolicy: types.DocumentPolicy(policy)}
	if s.models != nil {
		usage, err := s.modelUsage(ctx, actor, "", departmentID)
		if err != nil {
			return "", err
		}
		if usage.Text.ID == "" || usage.Embedding.ID == "" {
			return "", invalid("请联系管理员检查部门库的文本与向量默认模型")
		}
		kb.SummaryModelID, kb.EmbeddingModelID = usage.Text.ID, usage.Embedding.ID
	}
	if err := s.native.PrepareKnowledgeBase(nctx, &kb); err != nil {
		return "", detailed{ErrInvalid, fmt.Sprintf("无法创建知识库：%v", err)}
	}
	if kb.TenantID != tenantID {
		return "", ErrUnavailable
	}
	// Step 3: publish the row and its department grant atomically.
	err = s.tx(ctx, func(tx *gorm.DB) error {
		v2, err := loadViewer(tx, actor.UserID)
		if err != nil {
			return err
		}
		if !v2.administers(departmentID) {
			return forbidden("仅部门管理员可以创建部门知识库")
		}
		settings, err := loadSettings(tx)
		if err != nil {
			return err
		}
		if err := tx.Create(&kb).Error; err != nil {
			return err
		}
		return tx.Create(&grantRow{ID: uuid.NewString(), KBID: kb.ID, OwnerTenantID: tenantID, SubjectType: SubjectDepartment,
			SubjectID: departmentID, Level: settings.DepartmentDefaultLevel, CreatedBy: actor.UserID, CreatedAt: s.now().UTC()}).Error
	})
	if err != nil {
		return "", err
	}
	return kb.ID, nil
}
