package bankaccess

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrLibrarySetup = errors.New("department library configuration incomplete")

type DepartmentLibrary struct {
	Organization *DepartmentView `json:"organization,omitempty"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Department   *DepartmentView `json:"department"`
	CanManage    bool            `json:"can_manage"`
}
type DepartmentLibraryList struct {
	Revision   int64               `json:"revision"`
	CanCreate  bool                `json:"can_create"`
	Department *DepartmentView     `json:"department"`
	Libraries  []DepartmentLibrary `json:"libraries"`
}
type LibraryChange struct {
	Revision int64             `json:"revision"`
	Library  DepartmentLibrary `json:"library"`
}
type LibraryMember struct {
	UserID           string   `json:"user_id"`
	Name             string   `json:"name"`
	Roles            []string `json:"roles"`
	AssignableRoles  []string `json:"assignable_roles"`
	AdditionalPolicy bool     `json:"additional_policy,omitempty"`
}
type LibraryPeople struct {
	Revision int64           `json:"revision"`
	Members  []LibraryMember `json:"members"`
}
type ReviewerChoice struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

var libraryRoleOrder = []string{"reader", "author", "reviewer"}
var libraryRoleActions = map[string][]Action{"reader": {Catalog, ReadDerived, Search, Cite}, "author": {Author}, "reviewer": {Review}}

func boundedLibraryName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 80 &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0 && !strings.ContainsAny(name, "<>&")
}
func managedBankMember(p Policy, m Member) bool {
	return m.EmployeeID != "" && p.DepartmentOrganizations[m.Department] != ""
}
func managerOf(a Actor, p Policy, kb string) bool {
	m := p.Members[a.UserID]
	lib, ok := p.Libraries[kb]
	return ok && m.Active && managedBankMember(p, m) && m.DepartmentManager && a.Role.HasPermission(types.TenantRoleContributor) && m.Department == lib.Department
}
func mayCreateLibrary(a Actor, p Policy) bool {
	m := p.Members[a.UserID]
	return m.Active && managedBankMember(p, m) && (m.DepartmentManager || m.CanCreateLibrary) && a.Role.HasPermission(types.TenantRoleContributor)
}

// NativeWorkspaceCreationBlocked is subtractive. In a formally bootstrapped
// bank workspace all authenticated principals must use the governed creation
// path. This includes unassigned staff, suspended bank identities and API keys;
// a tenant without a bank directory keeps its native behavior.
func (s *Service) NativeWorkspaceCreationBlocked(ctx context.Context) (bool, error) {
	if ctx == nil {
		return false, ErrUnavailable
	}
	a, ok := ctx.Value(types.CallerContextKey).(types.Caller)
	if !ok || a.TenantID == 0 {
		return false, ErrUnavailable
	}
	st, e := s.state(ctx, a.TenantID)
	if e != nil {
		return false, e
	}
	if !st.valid {
		if st.revision > 0 {
			return false, ErrUnavailable
		}
		return false, nil
	}
	return nativeLibraryCreationBlocked(st.value), nil
}

// Read under a short policy/native admission epoch; writes take an exclusive
// policy lock before building their state and compare-and-swap the exact revision.
func (s *Service) libraryTxn(ctx context.Context, expected int64, run func(*gorm.DB, Actor, policyState) error) error {
	db, e := s.connection(ctx)
	if e != nil {
		return e
	}
	a, ok := ActorFromContext(ctx)
	if !ok {
		return ErrDenied
	}
	return db.Transaction(func(tx *gorm.DB) error {
		strength := "SHARE"
		if expected != 0 {
			strength = "UPDATE"
		}
		var rev policyRow
		err := tx.Table("bank_access_policies").Select("revision").Where("tenant_id=?", a.TenantID).Clauses(clause.Locking{Strength: strength}).Take(&rev).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if err != nil {
			return ErrUnavailable
		}
		epoch, e := accessEpoch(ctx, tx, a)
		if e != nil {
			return e
		}
		actor, st, e := New(tx).localSession(ctx)
		if e != nil {
			return e
		}
		if actor.UserID != a.UserID || !st.valid || !st.value.Members[a.UserID].Active {
			return ErrDenied
		}
		if st.revision != epoch || rev.Revision != epoch {
			return ErrConflict
		}
		if expected != 0 && expected != epoch {
			return ErrConflict
		}
		return run(tx, actor, st)
	})
}
func nativeDeptKB(tx *gorm.DB, st policyState, a Actor, id string) (types.KnowledgeBase, error) {
	var kb types.KnowledgeBase
	if !st.markers[id] || st.value.Libraries[id].Department == "" {
		return kb, ErrDenied
	}
	e := tx.Model(&types.KnowledgeBase{}).Select("id", "name", "tenant_id", "creator_id").
		Where("tenant_id=? AND id=? AND type=? AND is_temporary=?", a.TenantID, id, types.KnowledgeBaseTypeDocument, false).Take(&kb).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return kb, ErrDenied
	}
	if e != nil {
		return kb, ErrUnavailable
	}
	return kb, nil
}
func departmentLibrary(a Actor, st policyState, kb types.KnowledgeBase) DepartmentLibrary {
	dept := st.value.Libraries[kb.ID].Department
	var org *DepartmentView
	if id := st.value.DepartmentOrganizations[dept]; id != "" && st.value.Organizations[id] != "" {
		org = &DepartmentView{ID: id, Name: st.value.Organizations[id]}
	}
	return DepartmentLibrary{ID: kb.ID, Name: kb.Name, Department: departmentView(st, dept), Organization: org, CanManage: managerOf(a, st.value, kb.ID)}
}
func (s *Service) ListDepartmentLibraries(ctx context.Context) (DepartmentLibraryList, error) {
	out := DepartmentLibraryList{Libraries: []DepartmentLibrary{}}
	e := s.libraryTxn(ctx, 0, func(tx *gorm.DB, a Actor, st policyState) error {
		m := st.value.Members[a.UserID]
		out.Revision = st.revision
		out.Department = departmentView(st, m.Department)
		out.CanCreate = mayCreateLibrary(a, st.value)
		var ids []string
		now := time.Now().UTC()
		for id := range st.markers {
			_, exposed := scopedWorkspace(st, a, id, now)
			if managerOf(a, st.value, id) || exposed || (managedBankMember(st.value, m) && m.Department == st.value.Libraries[id].Department) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		var rows []types.KnowledgeBase
		e := tx.Model(&types.KnowledgeBase{}).Select("id", "name", "tenant_id", "creator_id").Where("tenant_id=? AND id IN ? AND type=? AND is_temporary=?", a.TenantID, ids, types.KnowledgeBaseTypeDocument, false).Order("name,id").Find(&rows).Error
		if e != nil {
			return ErrUnavailable
		}
		now = time.Now().UTC()
		for _, kb := range rows {
			_, exposed := scopedWorkspace(st, a, kb.ID, now)
			if managerOf(a, st.value, kb.ID) || exposed || (kb.CreatorID == a.UserID && managedBankMember(st.value, m) && st.value.Libraries[kb.ID].Department == m.Department) {
				out.Libraries = append(out.Libraries, departmentLibrary(a, st, kb))
			}
		}
		return nil
	})
	return out, e
}

func commitDepartmentLibrary(tx *gorm.DB, a Actor, st policyState, id, action string) (int64, error) {
	if !validPolicy(st.value) || st.revision <= 0 || st.revision == math.MaxInt64 {
		return 0, ErrInvalid
	}
	b, e := json.Marshal(st.value)
	if e != nil || len(b) > MaxPolicyBytes {
		return 0, ErrInvalid
	}
	next := st.revision + 1
	q := tx.Table("bank_access_policies").Where("tenant_id=? AND revision=?", a.TenantID, st.revision).Updates(map[string]any{"revision": next, "policy_json": string(b)})
	if q.Error != nil {
		return 0, ErrUnavailable
	}
	if q.RowsAffected != 1 {
		return 0, ErrConflict
	}
	// No library titles, user names or plaintext document data in receipts.
	ev := Event{ID: uuid.NewString(), TenantID: a.TenantID, ActorID: a.UserID, KBID: id, Action: action, Outcome: "allowed", Reason: "revision", PolicyRevision: next, OccurredAt: time.Now().UTC()}
	if tx.Create(&ev).Error != nil {
		return 0, ErrUnavailable
	}
	return next, nil
}

func departmentModel(tx *gorm.DB, tenant uint64) (string, error) {
	// Controlled text must not be handed to an arbitrary first available
	// embedding provider. Require an explicitly selected workspace model.
	var t types.Tenant
	if e := tx.Model(&types.Tenant{}).Select("id", "default_settings").Where("id=?", tenant).Take(&t).Error; e != nil {
		return "", ErrUnavailable
	}
	if t.DefaultSettings == nil || t.DefaultSettings.EmbeddingModelID == "" {
		return "", ErrLibrarySetup
	}
	id := t.DefaultSettings.EmbeddingModelID
	var n int64
	q := tx.Model(&types.Model{}).Where("id=? AND type=? AND status=? AND (tenant_id=? OR is_builtin=?)", id, types.ModelTypeEmbedding, types.ModelStatusActive, tenant, true).Count(&n)
	if q.Error != nil {
		return "", ErrUnavailable
	}
	if n != 1 {
		return "", ErrLibrarySetup
	}
	return id, nil
}
func (s *Service) ChangeDepartmentLibrary(ctx context.Context, id, name string, revision int64) (LibraryChange, error) {
	var out LibraryChange
	if revision <= 0 || !boundedLibraryName(name) {
		return out, ErrInvalid
	}
	e := s.libraryTxn(ctx, revision, func(tx *gorm.DB, a Actor, st policyState) error {
		m := st.value.Members[a.UserID]
		// Never reclassify an existing ordinary library or copy content. A new
		// row, permanent marker, library policy and receipt become visible together.
		var kb types.KnowledgeBase
		var e error
		action := "library_create"
		if id == "" {
			if !mayCreateLibrary(a, st.value) {
				return ErrDenied
			}
		} else {
			if !managerOf(a, st.value, id) {
				return ErrDenied
			}
			kb, e = nativeDeptKB(tx, st, a, id)
			if e != nil {
				return e
			}
			action = "library_rename"
		}
		var names []string
		for marked := range st.markers {
			if marked != id && st.value.Libraries[marked].Department == m.Department {
				names = append(names, marked)
			}
		}
		if len(names) > 0 {
			var n int64
			q := tx.Model(&types.KnowledgeBase{}).Where("tenant_id=? AND id IN ? AND name=?", a.TenantID, names, name).Count(&n)
			if q.Error != nil {
				return ErrUnavailable
			}
			if n > 0 {
				return ErrConflict
			}
		}
		if id == "" {
			if len(st.markers) >= MaxLibraries {
				return ErrInvalid
			}
			embed, e := departmentModel(tx, a.TenantID)
			if e != nil {
				return e
			}
			kb = types.KnowledgeBase{ID: uuid.NewString(), Name: name, TenantID: a.TenantID, CreatorID: a.UserID, Type: types.KnowledgeBaseTypeDocument, EmbeddingModelID: embed}
			kb.EnsureDefaults()
			if tx.Create(&kb).Error != nil {
				return ErrUnavailable
			}
			if tx.Table("bank_access_libraries").Create(map[string]any{"tenant_id": a.TenantID, "kb_id": kb.ID}).Error != nil {
				return ErrUnavailable
			}
			st.value.Libraries[kb.ID] = LibraryPolicy{Department: m.Department, Scope: Scope{Classification: Internal}}
		} else {
			q := tx.Model(&types.KnowledgeBase{}).Where("id=? AND tenant_id=?", id, a.TenantID).Update("name", name)
			if q.Error != nil {
				return ErrUnavailable
			}
			if q.RowsAffected != 1 {
				return ErrConflict
			}
			kb.Name = name
		}
		next, e := commitDepartmentLibrary(tx, a, st, kb.ID, action)
		if e != nil {
			return e
		}
		out = LibraryChange{next, departmentLibrary(a, st, kb)}
		return nil
	})
	return out, e
}

type deptCandidate struct {
	ID, Name string
	Role     types.TenantRole
}

func candidateRows(tx *gorm.DB, a Actor, p Policy, dept string) ([]deptCandidate, error) {
	var ids []string
	for id, m := range p.Members {
		if m.Active && m.Department == dept {
			ids = append(ids, id)
		}
	}
	return namedCandidates(tx, a, ids)
}

// Names are queried only for the supplied policy-admitted IDs. Reviewer
// selection does not expose the department directory or contact records.
func nativeCandidates(tx *gorm.DB, a Actor, ids []string) *gorm.DB {
	return tx.Table("tenant_members tm").
		Joins("JOIN users u ON u.id=tm.user_id AND u.deleted_at IS NULL AND u.is_active=?", true).
		Where("tm.tenant_id=? AND tm.status=? AND tm.deleted_at IS NULL AND tm.user_id IN ?", a.TenantID, types.TenantMemberStatusActive, ids)
}

func namedCandidates(tx *gorm.DB, a Actor, ids []string) ([]deptCandidate, error) {
	out := []deptCandidate{}
	if len(ids) == 0 {
		return out, nil
	}
	e := nativeCandidates(tx, a, ids).Select("tm.user_id AS id, u.username AS name, tm.role").
		Order("u.username,tm.user_id").Scan(&out).Error
	if e != nil {
		return nil, ErrUnavailable
	}
	return out, nil
}
func directLibraryRule(r Rule, m Member) bool {
	return r.Subject == (Subject{Kind: "employee", ID: m.EmployeeID}) && r.Effect == "allow" && !r.CrossDepartment && r.ExpiresAt == ""
}
func libraryAction(a Action) bool {
	for _, as := range libraryRoleActions {
		if slices.Contains(as, a) {
			return true
		}
	}
	return false
}
func roleProjection(st policyState, a Actor, kb string, c deptCandidate) LibraryMember {
	m := st.value.Members[c.ID]
	l := st.value.Libraries[kb]
	out := LibraryMember{UserID: c.ID, Name: c.Name, Roles: []string{}, AssignableRoles: []string{}}
	have := map[Action]bool{}
	now := time.Now().UTC()
	for _, r := range l.Rules {
		// A past employee lease is preserved as a deny-by-default fence after
		// transfer/offboarding. Unlike an active special grant or explicit
		// deny, it must not prevent a newly authorized manager reassigning a
		// simple duty after a verified return to the department.
		if r.Effect == "allow" && r.ExpiresAt != "" {
			if expires, e := time.Parse(time.RFC3339Nano, r.ExpiresAt); e == nil && !now.Before(expires) {
				continue
			}
		}
		if libraryAction(r.Action) && memberMatches(m, r.Subject) {
			if directLibraryRule(r, m) {
				have[r.Action] = true
			} else {
				out.AdditionalPolicy = true
			}
		}
	}
	for _, role := range libraryRoleOrder {
		var n int
		for _, ac := range libraryRoleActions[role] {
			if have[ac] {
				n++
			}
		}
		if n == len(libraryRoleActions[role]) {
			out.Roles = append(out.Roles, role)
		} else if n > 0 {
			out.AdditionalPolicy = true
		}
	}
	if c.ID != a.UserID && !out.AdditionalPolicy && c.Role.IsValid() {
		out.AssignableRoles = append(out.AssignableRoles, "reader")
		if c.Role.HasPermission(types.TenantRoleContributor) {
			out.AssignableRoles = append(out.AssignableRoles, "author", "reviewer")
		}
	}
	return out
}
func (s *Service) DepartmentLibraryMembers(ctx context.Context, kb string) (LibraryPeople, error) {
	out := LibraryPeople{Members: []LibraryMember{}}
	e := s.libraryTxn(ctx, 0, func(tx *gorm.DB, a Actor, st policyState) error {
		if !managerOf(a, st.value, kb) {
			return ErrDenied
		}
		if _, e := nativeDeptKB(tx, st, a, kb); e != nil {
			return e
		}
		cs, e := candidateRows(tx, a, st.value, st.value.Libraries[kb].Department)
		if e != nil {
			return e
		}
		out.Revision = st.revision
		for _, c := range cs {
			out.Members = append(out.Members, roleProjection(st, a, kb, c))
		}
		return nil
	})
	return out, e
}
func (s *Service) SetDepartmentLibraryRoles(ctx context.Context, kb, target string, revision int64, roles []string) (int64, error) {
	if revision <= 0 || !validIdentifier(target) || roles == nil || len(roles) > len(libraryRoleOrder) {
		return 0, ErrInvalid
	}
	requested := map[string]bool{}
	for _, role := range roles {
		if requested[role] || !slices.Contains(libraryRoleOrder, role) {
			return 0, ErrInvalid
		}
		requested[role] = true
	}
	var next int64
	e := s.libraryTxn(ctx, revision, func(tx *gorm.DB, a Actor, st policyState) error {
		if target == a.UserID || !managerOf(a, st.value, kb) {
			return ErrDenied
		}
		if _, e := nativeDeptKB(tx, st, a, kb); e != nil {
			return e
		}
		l := st.value.Libraries[kb]
		candidates, e := candidateRows(tx, a, st.value, l.Department)
		if e != nil {
			return e
		}
		idx := slices.IndexFunc(candidates, func(c deptCandidate) bool { return c.ID == target })
		if idx < 0 {
			return ErrDenied
		}
		c := candidates[idx]
		p := roleProjection(st, a, kb, c)
		if len(p.AssignableRoles) == 0 {
			return ErrDenied
		}
		for role := range requested {
			if !slices.Contains(p.AssignableRoles, role) {
				return ErrDenied
			}
		}
		m := st.value.Members[target]
		rr := make([]Rule, 0, len(l.Rules))
		for _, r := range l.Rules {
			if !(libraryAction(r.Action) && directLibraryRule(r, m)) {
				rr = append(rr, r)
			}
		}
		for _, role := range libraryRoleOrder {
			if requested[role] {
				for _, action := range libraryRoleActions[role] {
					rr = append(rr, Rule{Action: action, Effect: "allow", Subject: Subject{Kind: "employee", ID: m.EmployeeID}})
				}
			}
		}
		l.Rules = rr
		st.value.Libraries[kb] = l
		next, e = commitDepartmentLibrary(tx, a, st, kb, "library_members")
		if e != nil {
			return e
		}
		stable := []string{}
		for _, role := range libraryRoleOrder {
			if requested[role] {
				stable = append(stable, role)
			}
		}
		if tx.Table("bank_library_duty_changes").Create(map[string]any{"tenant_id": a.TenantID, "revision": next, "kb_id": kb, "actor_id": a.UserID, "target_user_id": target, "previous_roles": strings.Join(p.Roles, ","), "assigned_roles": strings.Join(stable, ","), "occurred_at": time.Now().UTC()}).Error != nil {
			return ErrUnavailable
		}
		return nil
	})
	return next, e
}
func eligibleReviewer(a Actor, st policyState, kb string, c deptCandidate, at time.Time) bool {
	if c.ID == a.UserID || !c.Role.HasPermission(types.TenantRoleContributor) {
		return false
	}
	return decideAt(st, Actor{TenantID: a.TenantID, UserID: c.ID, Role: c.Role}, true, Resource{TenantID: a.TenantID, KBID: kb, NativeAllowed: true}, Review, at).Allowed
}
func reviewerRequester(tx *gorm.DB, a Actor, st policyState, kb string, now time.Time) error {
	if !st.markers[kb] || !decideAt(st, a, true, Resource{TenantID: a.TenantID, KBID: kb, NativeAllowed: true}, Author, now).Allowed {
		return ErrDenied
	}
	_, e := nativeDeptKB(tx, st, a, kb)
	return e
}

func currentReviewers(tx *gorm.DB, a Actor, st policyState, kb string) ([]ReviewerChoice, error) {
	out := []ReviewerChoice{}
	now := time.Now().UTC()
	if e := reviewerRequester(tx, a, st, kb, now); e != nil {
		return nil, e
	}
	// A Contributor is used here only to evaluate the bank policy. It is
	// never used as evidence of native permission. This prefilter preserves
	// existing explicit cross-department grants, including their expiry and
	// all existing workspace/library denies, before reading any username.
	var ids []string
	for id := range st.value.Members {
		if eligibleReviewer(a, st, kb, deptCandidate{ID: id, Role: types.TenantRoleContributor}, now) {
			ids = append(ids, id)
		}
	}
	candidates, e := namedCandidates(tx, a, ids)
	if e != nil {
		return nil, e
	}
	for _, c := range candidates {
		if eligibleReviewer(a, st, kb, c, time.Now().UTC()) {
			out = append(out, ReviewerChoice{c.ID, c.Name})
		}
	}
	return out, nil
}
func (s *Service) DepartmentLibraryReviewers(ctx context.Context, kb string) ([]ReviewerChoice, error) {
	var out []ReviewerChoice
	e := s.libraryTxn(ctx, 0, func(tx *gorm.DB, a Actor, st policyState) error {
		var e error
		out, e = currentReviewers(tx, a, st, kb)
		return e
	})
	return out, e
}

// ReviewerEligible rechecks the same candidate inside the protected draft
// write transaction, rather than trusting a picker response or raw account ID.
func (s *Service) ReviewerEligible(ctx context.Context, tx *gorm.DB, kb, user string) error {
	if tx == nil || tx.Statement == nil {
		return ErrUnavailable
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return ErrUnavailable
	}
	a, st, e := New(tx).localSession(ctx)
	if e != nil {
		return e
	}
	now := time.Now().UTC()
	if e := reviewerRequester(tx, a, st, kb, now); e != nil {
		return e
	}
	// In a write, verify only the exact submitted person without fetching a
	// directory or a display name. Pin their live role/status for this update.
	candidate := deptCandidate{ID: user, Role: types.TenantRoleContributor}
	if !eligibleReviewer(a, st, kb, candidate, now) {
		return ErrDenied
	}
	var native struct{ Role types.TenantRole }
	q := nativeCandidates(tx, a, []string{user}).Select("tm.role").
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&native)
	if errors.Is(q.Error, gorm.ErrRecordNotFound) {
		return ErrDenied
	}
	if q.Error != nil {
		return ErrUnavailable
	}
	candidate.Role = native.Role
	if !eligibleReviewer(a, st, kb, candidate, time.Now().UTC()) {
		return ErrDenied
	}
	return nil
}
