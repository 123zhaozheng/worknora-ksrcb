package bankaccess

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DepartmentView is projection-only. Labels come from the trusted tenant
// snapshot; the editable policy HTTP contract does not accept this map.
type DepartmentView struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

func departmentView(st policyState, id string) *DepartmentView {
	if !validIdentifier(id) {
		return nil
	}
	return &DepartmentView{ID: id, Name: st.value.DepartmentLabels[id]}
}

type Capabilities struct {
	TenantID                     uint64          `json:"tenant_id"`
	PolicyRevision               int64           `json:"policy_revision"`
	Employee                     bool            `json:"employee"`
	Administrator                bool            `json:"administrator"`
	Department                   *DepartmentView `json:"department,omitempty"`
	Organization                 *DepartmentView `json:"organization,omitempty"`
	BankDirectoryEnabled         bool            `json:"bank_directory_enabled"`
	NativeLibraryCreationBlocked bool            `json:"native_library_creation_blocked"`
	AssignmentStatus             string          `json:"assignment_status,omitempty"`
	DirectoryAdministrator       bool            `json:"directory_administrator,omitempty"`
	EmployeeID                   string          `json:"employee_id,omitempty"`
	DepartmentManager            bool            `json:"department_manager,omitempty"`
	CanCreateLibrary             bool            `json:"can_create_library,omitempty"`
	OrdinaryScopedSearch         bool            `json:"ordinary_scoped_search,omitempty"`
}

type Workspace struct {
	KBID             string          `json:"kb_id"`
	Name             string          `json:"name"`
	CanRead          bool            `json:"can_read"`
	CanAuthor        bool            `json:"can_author"`
	CanReview        bool            `json:"can_review"`
	Department       *DepartmentView `json:"department,omitempty"`
	CrossDepartment  bool            `json:"cross_department,omitempty"`
	CatalogExpiresAt *time.Time      `json:"catalog_expires_at,omitempty"`
	AuthorExpiresAt  *time.Time      `json:"author_expires_at,omitempty"`
	ReviewExpiresAt  *time.Time      `json:"review_expires_at,omitempty"`
}

func activeExpiration(d Decision) *time.Time {
	if !d.Allowed || d.proof == nil || d.proof.expiresAt.IsZero() {
		return nil
	}
	value := d.proof.expiresAt.UTC()
	return &value
}

func scopedWorkspace(st policyState, a Actor, kb string, now time.Time) (Workspace, bool) {
	r := Resource{TenantID: a.TenantID, KBID: kb, NativeAllowed: true}
	catalog := decideAt(st, a, true, r, Catalog, now)
	author := decideAt(st, a, true, r, Author, now)
	review := decideAt(st, a, true, r, Review, now)
	if !catalog.Allowed && !author.Allowed && !review.Allowed {
		return Workspace{}, false
	}
	owner := st.value.Libraries[kb].Department
	return Workspace{
		KBID: kb, CanRead: catalog.Allowed, CanAuthor: author.Allowed, CanReview: review.Allowed,
		Department: departmentView(st, owner), CrossDepartment: owner != st.value.Members[a.UserID].Department,
		CatalogExpiresAt: activeExpiration(catalog), AuthorExpiresAt: activeExpiration(author), ReviewExpiresAt: activeExpiration(review),
	}, true
}

type EditablePolicy struct {
	Revision  int64                    `json:"revision"`
	Space     Scope                    `json:"space"`
	Libraries map[string]LibraryPolicy `json:"libraries"`
}

func permittedAdmin(actor Actor, m Member) bool {
	return m.Active && m.PolicyAdmin && actor.Role.HasPermission(types.TenantRoleAdmin)
}

func (s *Service) localSession(ctx context.Context) (Actor, policyState, error) {
	a, ok := ActorFromContext(ctx)
	if !ok {
		return Actor{}, policyState{}, ErrDenied
	}
	st, err := s.state(ctx, a.TenantID)
	if err != nil {
		return Actor{}, policyState{}, err
	}
	if !st.valid {
		if st.revision > 0 {
			return Actor{}, policyState{}, ErrUnavailable
		}
		return Actor{TenantID: a.TenantID}, st, nil
	}
	a, active, err := s.liveActor(ctx, a)
	if err != nil {
		return Actor{}, policyState{}, err
	}
	if !active {
		return Actor{}, policyState{}, ErrDenied
	}
	return a, st, nil
}

func (s *Service) WhoAmI(ctx context.Context) (Capabilities, error) {
	a, st, err := s.localSession(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	out := Capabilities{TenantID: a.TenantID}
	out.BankDirectoryEnabled = nativeLibraryCreationBlocked(st.value)
	out.NativeLibraryCreationBlocked = out.BankDirectoryEnabled
	m, exists := st.value.Members[a.UserID]
	if out.BankDirectoryEnabled {
		out.AssignmentStatus = "unassigned"
		if exists && m.Department != "" {
			if m.Active {
				out.AssignmentStatus = "active"
			} else {
				out.AssignmentStatus = "inactive"
			}
		}
	}
	if exists && m.Active {
		out.Employee, out.PolicyRevision = true, st.revision
		out.Administrator = permittedAdmin(a, m)
		out.Department = departmentView(st, m.Department)
		out.DirectoryAdministrator = directoryAdmin(a, m)
		if !m.GeneratedSubject {
			out.EmployeeID = m.EmployeeID
		}
		out.DepartmentManager = m.DepartmentManager && a.Role.HasPermission(types.TenantRoleContributor)
		out.CanCreateLibrary = (m.CanCreateLibrary || m.DepartmentManager) && a.Role.HasPermission(types.TenantRoleContributor)
		if org := st.value.DepartmentOrganizations[m.Department]; org != "" {
			out.Organization = &DepartmentView{ID: org, Name: st.value.Organizations[org]}
		}
	}
	return out, nil
}

func (s *Service) Workspaces(ctx context.Context) ([]Workspace, error) {
	a, st, err := s.localSession(ctx)
	if err != nil {
		return nil, err
	}
	out := []Workspace{}
	if !st.valid || a.UserID == "" {
		return out, nil
	}
	ids := make([]string, 0)
	// The native current workspace is the upper bound. Only request names
	// after an exact current bank scope decision is present.
	now := time.Now().UTC()
	for kb := range st.markers {
		if _, allowed := scopedWorkspace(st, a, kb, now); allowed {
			ids = append(ids, kb)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var native []struct{ ID, Name string }
	if s.db.WithContext(ctx).Model(&types.KnowledgeBase{}).Select("id", "name").
		Where("tenant_id=? AND id IN ?", a.TenantID, ids).Order("id").Find(&native).Error != nil {
		return nil, ErrUnavailable
	}
	// The native metadata read may straddle a policy/directory or native
	// membership change. Re-read authoritative admission once and intersect
	// it with what was actually loaded; a newly acquired scope can appear on
	// the next request. This is a final request fence, not a guarantee
	// against changes occurring after the response starts.
	currentActor, current, err := s.localSession(ctx)
	if err != nil {
		return nil, err
	}
	if currentActor.TenantID != a.TenantID || currentActor.UserID != a.UserID || !current.valid {
		return out, nil
	}
	now = time.Now().UTC()
	for _, n := range native {
		item, allowed := scopedWorkspace(current, currentActor, n.ID, now)
		if !allowed {
			continue
		}
		item.Name = n.Name
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) administrator(ctx context.Context) (Actor, policyState, error) {
	a, st, e := s.localSession(ctx)
	if e != nil {
		return a, st, e
	}
	if !st.valid || !permittedAdmin(a, st.value.Members[a.UserID]) {
		return a, st, ErrDenied
	}
	return a, st, nil
}

// EffectiveScope reports the current administrator's own exact library-scope
// decisions at this revision. It does not describe per-document access or
// expand policy editing into Catalog, Author or Review.
type EffectiveScope struct {
	KBID       string `json:"kb_id"`
	CanCatalog bool   `json:"can_catalog"`
	CanAuthor  bool   `json:"can_author"`
	CanReview  bool   `json:"can_review"`
}

type PolicyView struct {
	EditablePolicy
	EffectiveScopes []EffectiveScope `json:"effective_scopes"`
}

func (s *Service) GetPolicy(ctx context.Context) (PolicyView, error) {
	a, st, e := s.administrator(ctx)
	if e != nil {
		return PolicyView{}, e
	}
	out := PolicyView{
		EditablePolicy:  EditablePolicy{Revision: st.revision, Space: st.value.Space, Libraries: st.value.Libraries},
		EffectiveScopes: []EffectiveScope{},
	}
	ids := make([]string, 0, len(st.value.Libraries))
	for id := range st.value.Libraries {
		if st.markers[id] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	// Resolve only authoritative IDs, never native KB or document names.
	// Orphaned, removed, and foreign resources cannot appear as effective.
	var native []string
	if s.db.WithContext(ctx).Model(&types.KnowledgeBase{}).
		Where("tenant_id=? AND id IN ?", a.TenantID, ids).
		Order("id").Pluck("id", &native).Error != nil {
		return PolicyView{}, ErrUnavailable
	}
	for _, id := range native {
		target := Resource{TenantID: a.TenantID, KBID: id, NativeAllowed: true}
		out.EffectiveScopes = append(out.EffectiveScopes, EffectiveScope{
			KBID:       id,
			CanCatalog: decideState(st, a, true, target, Catalog).Allowed,
			CanAuthor:  decideState(st, a, true, target, Author).Allowed,
			CanReview:  decideState(st, a, true, target, Review).Allowed,
		})
	}
	return out, nil
}

func (s *Service) UpdatePolicy(ctx context.Context, input EditablePolicy) (int64, error) {
	a, st, e := s.administrator(ctx)
	if e != nil {
		return 0, e
	}
	if input.Revision != st.revision {
		return 0, ErrConflict
	}
	if st.revision == math.MaxInt64 || input.Libraries == nil || len(input.Libraries) != len(st.value.Libraries) {
		return 0, ErrInvalid
	}
	for id, current := range st.value.Libraries {
		if next, ok := input.Libraries[id]; !ok || !st.markers[id] || next.Department != current.Department {
			return 0, ErrInvalid
		}
	}
	// Identity, active membership, clearance and provisioned owning
	// department are not editable by a Web policy administrator.
	payload := st.value // preserve trusted identity/directory extensions
	payload.Space, payload.Libraries = input.Space, input.Libraries
	if !validPolicy(payload) {
		return 0, ErrInvalid
	}
	if broadensEditor(st.value, payload, st.value.Members[a.UserID], time.Now().UTC()) {
		return 0, ErrDenied
	}
	raw, e := json.Marshal(payload)
	if e != nil || len(raw) > MaxPolicyBytes {
		return 0, ErrInvalid
	}
	next := st.revision + 1
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Table("bank_access_policies").Where("tenant_id=? AND revision=?", a.TenantID, st.revision).
			Where("EXISTS (SELECT 1 FROM tenant_members WHERE tenant_id=? AND user_id=? AND status=? AND deleted_at IS NULL AND role IN (?,?))",
				a.TenantID, a.UserID, types.TenantMemberStatusActive, types.TenantRoleAdmin, types.TenantRoleOwner).
			Updates(map[string]any{"revision": next, "policy_json": string(raw)})
		if q.Error != nil {
			return ErrUnavailable
		}
		if q.RowsAffected != 1 {
			return ErrConflict
		}
		ev := Event{ID: uuid.NewString(), TenantID: a.TenantID, ActorID: a.UserID,
			Action: "policy_update", Outcome: "allowed", Reason: "revision", PolicyRevision: next, OccurredAt: time.Now().UTC()}
		if tx.Create(&ev).Error != nil {
			return ErrUnavailable
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return next, nil
}

const auditRecentWindow = 7 * 24 * time.Hour
const auditMaxRows = 200

type AuditQuery struct {
	Limit   int
	KBID    string
	Action  string
	Outcome string
	Since   time.Time
}

// QueryAudit is a limited own-tenant metadata view, not a CSV, system-wide
// search or a retention guarantee.
func (s *Service) QueryAudit(ctx context.Context, in AuditQuery) ([]Event, error) {
	a, st, e := s.administrator(ctx)
	if e != nil {
		return nil, e
	}
	if in.Limit <= 0 || in.Limit > auditMaxRows ||
		(in.KBID != "" && !validIdentifier(in.KBID)) ||
		(in.Action != "" && in.Action != "policy_update" && !directoryAuditAction(in.Action) && !validAction(Action(in.Action))) ||
		(in.Outcome != "" && in.Outcome != "allowed" && in.Outcome != "denied") {
		return nil, ErrInvalid
	}
	if in.KBID != "" && !st.markers[in.KBID] {
		return nil, ErrDenied
	}
	now := time.Now().UTC()
	from := now.Add(-auditRecentWindow)
	if !in.Since.IsZero() {
		if in.Since.Before(from) || in.Since.After(now) {
			return nil, ErrInvalid
		}
		from = in.Since.UTC()
	}
	q := s.db.WithContext(ctx).Model(&Event{}).
		Select("id", "tenant_id", "actor_id", "kb_id", "doc_id", "action", "outcome", "reason", "policy_revision", "resource_version", "occurred_at").
		Where("tenant_id=? AND occurred_at>=? AND occurred_at<=?", a.TenantID, from, now)
	if in.KBID != "" {
		q = q.Where("kb_id=?", in.KBID)
	}
	if in.Action != "" {
		q = q.Where("action=?", in.Action)
	}
	if in.Outcome != "" {
		q = q.Where("outcome=?", in.Outcome)
	}
	out := []Event{}
	if q.Order("occurred_at DESC,id DESC").Limit(in.Limit).Find(&out).Error != nil {
		return nil, ErrUnavailable
	}
	if e := s.attachDirectoryTargets(ctx, a.TenantID, out); e != nil {
		return nil, e
	}
	return out, nil
}
