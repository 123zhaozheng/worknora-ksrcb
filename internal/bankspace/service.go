package bankspace

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// NativeKBPreparer runs the regular WeKnora create defaults and validation
// (the KnowledgeBaseService implements it) before a department library row
// is inserted.
type NativeKBPreparer interface {
	PrepareKnowledgeBase(context.Context, *types.KnowledgeBase) error
}

// Options configures a Service.
type Options struct {
	// NativeKB prepares department libraries like the native create endpoint.
	NativeKB NativeKBPreparer
	Models   interfaces.ModelService
	// Enrollment returns the registration store with native tenant
	// provisioning bound for this request (resolved outside transactions).
	Enrollment func(context.Context) *bankenrollment.Store
	// Now is a clock for tests; nil means time.Now.
	Now                  func() time.Time
	ClassificationLabels []string
	Shares               interfaces.KBShareService
}

// Service is the bank space store and policy engine.
type Service struct {
	db         *gorm.DB
	native     NativeKBPreparer
	models     interfaces.ModelService
	enrollment func(context.Context) *bankenrollment.Store
	now        func() time.Time
	scans      documentScans
	search     *searchServices
	labels     []string
	shares     interfaces.KBShareService
}

// New builds a Service on the native database.
func New(db *gorm.DB, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{db: db.Session(&gorm.Session{Logger: logger.Discard}), native: o.NativeKB, enrollment: o.Enrollment, now: o.Now,
		labels: classificationLabels(o.ClassificationLabels), shares: o.Shares, models: o.Models}
}

// Actor is a verified interactive Web user.
type Actor struct {
	TenantID uint64
	UserID   string
}

// WebActor returns the human behind a native Web session. API keys, MCP,
// shared agents, internal dispatch and delegated (acting-via) execution never
// qualify, so they gain nothing from bank grants (contract §4.5).
func WebActor(ctx context.Context) (Actor, bool) {
	if ctx == nil || types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb {
		return Actor{}, false
	}
	c, hasCaller := ctx.Value(types.CallerContextKey).(types.Caller)
	p, hasPrincipal := ctx.Value(types.PrincipalContextKey).(types.Principal)
	if !hasCaller || !hasPrincipal || c.TenantID == 0 || c.UserID == "" || types.IsSyntheticUserID(c.UserID) ||
		p.Type != types.PrincipalWebUser || p.ID != c.UserID || p.ActingVia != "" {
		return Actor{}, false
	}
	if _, api := types.TenantAPIKeyScopeFromContext(ctx); api {
		return Actor{}, false
	}
	if _, delegated := types.InternalDispatchFromContext(ctx); delegated {
		return Actor{}, false
	}
	return Actor{TenantID: c.TenantID, UserID: c.UserID}, true
}

type adminDept struct {
	Dept
	TenantID *uint64
}

// viewer is the live identity a decision is made for.
type viewer struct {
	ID          string
	Name        string
	Email       string
	TenantID    uint64
	SystemAdmin bool
	Dept        *Dept
	Admin       []adminDept
	Groups      []string
}

func (v *viewer) administers(dept string) bool {
	for _, d := range v.Admin {
		if d.ID == dept {
			return true
		}
	}
	return false
}

func (s *Service) tx(ctx context.Context, f func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(f)
}

// loadViewer reads the live, active user; inactive or deleted users get nothing.
func loadViewer(db *gorm.DB, uid string) (*viewer, error) {
	var u struct {
		ID            string
		Username      string
		Email         string
		TenantID      uint64
		IsSystemAdmin bool
	}
	r := db.Table("users").Select("id, username, email, tenant_id, is_system_admin").
		Where("id=? AND is_active=? AND deleted_at IS NULL", uid, true).Take(&u)
	if errors.Is(r.Error, gorm.ErrRecordNotFound) {
		return nil, ErrForbidden
	}
	if r.Error != nil {
		return nil, r.Error
	}
	v := &viewer{ID: u.ID, Name: u.Username, Email: u.Email, TenantID: u.TenantID, SystemAdmin: u.IsSystemAdmin}
	var dept []Dept
	if err := db.Table("bank_members m").Joins("JOIN bank_departments d ON d.id=m.department_id").
		Where("m.user_id=? AND d.enabled=?", uid, true).Select("d.id, d.name").Scan(&dept).Error; err != nil {
		return nil, err
	}
	if len(dept) > 0 {
		v.Dept = &dept[0]
	}
	if err := db.Table("bank_department_admins a").Joins("JOIN bank_departments d ON d.id=a.department_id").
		Where("a.user_id=? AND d.enabled=?", uid, true).Select("d.id AS id, d.name AS name, d.tenant_id AS tenant_id").
		Order("d.name, d.id").Scan(&v.Admin).Error; err != nil {
		return nil, err
	}
	if err := db.Raw("SELECT id FROM bank_user_groups WHERE owner_user_id=? UNION SELECT group_id FROM bank_user_group_members WHERE user_id=?", uid, uid).
		Scan(&v.Groups).Error; err != nil {
		return nil, err
	}
	return v, nil
}

func loadSettings(db *gorm.DB) (Settings, error) {
	out := defaultSettings()
	var row struct {
		RegistrationRequiresApproval bool
		ApproverRule                 string
		EscalateAfterDays            int
		PlazaMaxLevel                string
		PlazaWatermark               bool
		DepartmentDefaultLevel       string
	}
	r := db.Raw(`SELECT registration_requires_approval, approver_rule, escalate_after_days, plaza_max_level,
		plaza_watermark, department_default_level FROM bank_settings WHERE id=1`).Scan(&row)
	if r.Error != nil {
		return out, r.Error
	}
	if r.RowsAffected == 0 {
		return out, nil
	}
	out = Settings{RegistrationRequiresApproval: row.RegistrationRequiresApproval, ApproverRule: row.ApproverRule,
		EscalateAfterDays: row.EscalateAfterDays, PlazaMaxLevel: Level(row.PlazaMaxLevel), PlazaWatermark: row.PlazaWatermark,
		DepartmentDefaultLevel: Level(row.DepartmentDefaultLevel)}
	if !out.PlazaMaxLevel.Grantable() {
		out.PlazaMaxLevel = LevelRead
	}
	if !out.DepartmentDefaultLevel.Grantable() {
		out.DepartmentDefaultLevel = LevelRead
	}
	return out, nil
}

type kbRow struct {
	ID          string
	Name        string
	Description string
	Type        string
	TenantID    uint64
	CreatorID   string
	UpdatedAt   time.Time
}

const kbColumns = "id, name, description, type, tenant_id, creator_id, updated_at"

func liveKBs(db *gorm.DB) *gorm.DB {
	return db.Table("knowledge_bases").Select(kbColumns).Where("deleted_at IS NULL AND is_temporary=?", false)
}

func loadKB(db *gorm.DB, id string) (kbRow, error) {
	var kb kbRow
	if strings.TrimSpace(id) == "" {
		return kb, ErrNotFound
	}
	r := liveKBs(db).Where("id=?", id).Take(&kb)
	if errors.Is(r.Error, gorm.ErrRecordNotFound) {
		return kb, ErrNotFound
	}
	return kb, r.Error
}

type grantRow struct {
	HasApprovedBatch bool `gorm:"->;-:migration"`
	ID               string
	KBID             string `gorm:"column:kb_id"`
	OwnerTenantID    uint64
	SubjectType      string
	SubjectID        string
	Level            Level
	Watermark        bool
	Reshare          bool
	Category         *string
	CreatedBy        string
	CreatedAt        time.Time
}

func (grantRow) TableName() string { return "bank_kb_grants" }

// grantsFor loads the grants that can reach v, optionally for some KBs only.
func grantsFor(db *gorm.DB, v *viewer, kbIDs []string) ([]grantRow, error) {
	conds := []string{"(subject_type='user' AND subject_id=?)", "subject_type='plaza'"}
	args := []any{v.ID}
	if len(v.Groups) > 0 {
		conds = append(conds, "(subject_type='group' AND subject_id IN ?)")
		args = append(args, v.Groups)
	}
	if v.Dept != nil {
		conds = append(conds, "(subject_type='department' AND subject_id=?)")
		args = append(args, v.Dept.ID)
	}
	q := db.Model(&grantRow{}).Select(`bank_kb_grants.*, EXISTS (
        SELECT 1 FROM bank_plaza_batch_items i WHERE i.grant_id=bank_kb_grants.id
    ) AS has_approved_batch`).Where("("+strings.Join(conds, " OR ")+")", args...)
	if kbIDs != nil {
		if len(kbIDs) == 0 {
			return nil, nil
		}
		q = q.Where("kb_id IN ?", kbIDs)
	}
	var out []grantRow
	err := q.Find(&out).Error
	return out, err
}

// departmentTenants maps every department space tenant to its department.
func departmentTenants(db *gorm.DB) (map[uint64]Dept, error) {
	var rows []struct {
		ID       string
		Name     string
		TenantID uint64
	}
	if err := db.Table("bank_departments").Where("tenant_id IS NOT NULL").Select("id, name, tenant_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint64]Dept, len(rows))
	for _, r := range rows {
		out[r.TenantID] = Dept{ID: r.ID, Name: r.Name}
	}
	return out, nil
}

// decision is the request-local policy state for one viewer.
type decision struct {
	v        *viewer
	settings Settings
	depts    map[uint64]Dept
	grants   map[string][]grantRow
}

func newDecision(db *gorm.DB, v *viewer, kbIDs []string) (*decision, error) {
	settings, err := loadSettings(db)
	if err != nil {
		return nil, err
	}
	depts, err := departmentTenants(db)
	if err != nil {
		return nil, err
	}
	rows, err := grantsFor(db, v, kbIDs)
	if err != nil {
		return nil, err
	}
	d := &decision{v: v, settings: settings, depts: depts, grants: map[string][]grantRow{}}
	for _, g := range rows {
		d.grants[g.KBID] = append(d.grants[g.KBID], g)
	}
	return d, nil
}

// owns reports manage rights: the personal owner or a department admin.
func (d *decision) owns(kb kbRow) bool {
	if kb.TenantID != 0 && kb.TenantID == d.v.TenantID {
		return true
	}
	if dept, ok := d.depts[kb.TenantID]; ok && d.v.administers(dept.ID) {
		return true
	}
	return false
}

// effectiveGrant applies the plaza policy (level cap and forced watermark).
func (d *decision) effectiveGrant(g grantRow) (Level, bool) {
	level, watermark := g.Level, g.Watermark
	if g.SubjectType == SubjectPlaza {
		level = minLevel(level, d.settings.PlazaMaxLevel)
		if d.settings.PlazaWatermark {
			watermark = true
		}
	}
	return level, watermark
}

// access is max over user / group / department / plaza grants; the owner is
// always manage (contract §1.3).
func (d *decision) access(kb kbRow) Access {
	if d.owns(kb) {
		return Access{Level: LevelManage}
	}
	out := Access{}
	direct := false
	for _, g := range d.grants[kb.ID] {
		if g.SubjectType != SubjectPlaza && g.Level.Grantable() {
			direct = true
			break
		}
	}
	for _, g := range d.grants[kb.ID] {
		// A legacy card is not an authority to raise another grant.
		if direct && g.SubjectType == SubjectPlaza && !g.HasApprovedBatch {
			continue
		}
		level, watermark := d.effectiveGrant(g)
		if !level.Grantable() {
			continue
		}
		switch {
		case level.rank() > out.Level.rank():
			out.Level, out.Watermark = level, watermark
		case level == out.Level && !watermark:
			out.Watermark = false
		}
		if g.Reshare && g.SubjectType != SubjectPlaza {
			out.Reshare = true
		}
	}
	if out.Level == LevelNone {
		return Access{}
	}
	return out
}

// Effective returns userID's access to kbID. Unknown or inactive users and
// deleted libraries have no access.
func (s *Service) Effective(ctx context.Context, userID, kbID string) (Access, error) {
	return s.EffectiveDB(s.db.WithContext(ctx), userID, kbID)
}

// EffectiveDB is Effective on an explicit handle (for example an open
// transaction on the single-connection SQLite deployment).
func (s *Service) EffectiveDB(db *gorm.DB, userID, kbID string) (Access, error) {
	v, err := loadViewer(db, userID)
	if errors.Is(err, ErrForbidden) {
		return Access{}, nil
	}
	if err != nil {
		return Access{}, err
	}
	kb, err := loadKB(db, kbID)
	if errors.Is(err, ErrNotFound) {
		return Access{}, nil
	}
	if err != nil {
		return Access{}, err
	}
	d, err := newDecision(db, v, []string{kb.ID})
	if err != nil {
		return Access{}, err
	}
	return d.access(kb), nil
}

// ForeignLibrary is a library outside the caller's tenant with its access.
type ForeignLibrary struct {
	KB     *types.KnowledgeBase
	Access Access
}

// ForeignLibraries lists every library outside the user's home tenant that
// the user reaches through bank grants or department administration.
func (s *Service) ForeignLibraries(ctx context.Context, userID string, minimum Level) ([]ForeignLibrary, error) {
	db := s.db.WithContext(ctx)
	v, err := loadViewer(db, userID)
	if errors.Is(err, ErrForbidden) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, d, err := s.visible(db, v)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	levels := map[string]Access{}
	for _, e := range entries {
		if e.kb.TenantID == v.TenantID {
			continue
		}
		a := d.access(e.kb)
		if a.Level.AtLeast(minimum) {
			ids = append(ids, e.kb.ID)
			levels[e.kb.ID] = a
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var kbs []*types.KnowledgeBase
	if err := db.Where("id IN ? AND deleted_at IS NULL", ids).Find(&kbs).Error; err != nil {
		return nil, err
	}
	out := make([]ForeignLibrary, 0, len(kbs))
	for _, kb := range kbs {
		out = append(out, ForeignLibrary{KB: kb, Access: levels[kb.ID]})
	}
	return out, nil
}

type visibleEntry struct {
	kb kbRow
}

// visible collects every library the viewer can reach at all.
func (s *Service) visible(db *gorm.DB, v *viewer) ([]visibleEntry, *decision, error) {
	d, err := newDecision(db, v, nil)
	if err != nil {
		return nil, nil, err
	}
	tenants := []uint64{v.TenantID}
	for _, a := range v.Admin {
		if a.TenantID != nil {
			tenants = append(tenants, *a.TenantID)
		}
	}
	var rows []kbRow
	q := liveKBs(db).Where("tenant_id IN ?", tenants)
	if len(d.grants) > 0 {
		ids := make([]string, 0, len(d.grants))
		for id := range d.grants {
			ids = append(ids, id)
		}
		q = liveKBs(db).Where("(tenant_id IN ? OR id IN ?)", tenants, ids)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	out := make([]visibleEntry, 0, len(rows))
	for _, kb := range rows {
		if d.access(kb).Level != LevelNone {
			out = append(out, visibleEntry{kb: kb})
		}
	}
	return out, d, nil
}
