package bankaccess

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NativeKBPreparer runs the regular WeKnora create defaults and validation
// before this service publishes the prepared row and its permanent marker.
type NativeKBPreparer interface {
	PrepareKnowledgeBase(context.Context, *types.KnowledgeBase) error
}

func permittedDepartmentAdmin(a Actor, m Member) bool {
	return m.Active && m.DepartmentAdmin && a.Role.HasPermission(types.TenantRoleContributor)
}

// A department assignment only satisfies the library's positive allow for
// these four operations. It cannot relax an explicit deny, clearance, the
// space/folder/document/version policy, a native grant or publication state.
func (p Policy) applyDepartmentReading(f *scopeFence, kb string, m Member, action Action) {
	switch action {
	case Catalog, ReadDerived, Search, Cite:
		if p.Libraries[kb].Department == m.Department && p.DepartmentReaders[kb][m.EmployeeID] {
			f.missing = false
			f.expiresAt = time.Time{}
		}
	}
}

type DepartmentLibrary struct {
	KBID      string `json:"kb_id"`
	Name      string `json:"name"`
	CanRename bool   `json:"can_rename"`
}
type DepartmentMember struct {
	EmployeeID string `json:"employee_id"`
	Name       string `json:"name,omitempty"`
}
type DepartmentDirectory struct {
	Department DepartmentView      `json:"department"`
	Revision   int64               `json:"revision"`
	Libraries  []DepartmentLibrary `json:"libraries"`
	Members    []DepartmentMember  `json:"members"`
}
type DepartmentReadAssignments struct {
	Revision    int64    `json:"revision"`
	EmployeeIDs []string `json:"employee_ids"`
}
type DepartmentChange struct {
	Revision int64  `json:"revision"`
	KBID     string `json:"kb_id"`
}
type departmentSession struct {
	a        Actor
	m        Member
	p        Policy
	revision int64
	tx       *gorm.DB
}

// The current directory and native membership are held together for each
// management projection or write. A policy edit, native revoke, stale tab or
// delegated principal cannot turn a department into an arbitrary tenant scope.
func (s *Service) inDepartment(ctx context.Context, expected *int64, f func(*departmentSession) error) error {
	a, ok := ActorFromContext(ctx)
	if !ok {
		return ErrDenied
	}
	if expected != nil && *expected <= 0 {
		return ErrInvalid
	}
	db, e := s.connection(ctx)
	if e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "SHARE"}
		if expected != nil {
			lock.Strength = "UPDATE"
		}
		var row policyRow
		e := tx.Table("bank_access_policies").Select("revision, policy_json").Where("tenant_id=?", a.TenantID).Clauses(lock).Take(&row).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if e != nil {
			return ErrUnavailable
		}
		p, e := decodePolicy(row.PolicyJSON)
		if e != nil || row.Revision <= 0 {
			return ErrUnavailable
		}
		var member types.TenantMember
		e = tx.Model(&types.TenantMember{}).Select("role").Where("tenant_id=? AND user_id=? AND status=?", a.TenantID, a.UserID, types.TenantMemberStatusActive).
			Clauses(clause.Locking{Strength: "SHARE"}).Take(&member).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if e != nil {
			return ErrUnavailable
		}
		if member.Role.Level() < a.Role.Level() {
			a.Role = member.Role
		}
		m := p.Members[a.UserID]
		if !permittedDepartmentAdmin(a, m) {
			return ErrDenied
		}
		if expected != nil && *expected != row.Revision {
			return ErrConflict
		}
		return f(&departmentSession{a: a, m: m, p: p, revision: row.Revision, tx: tx})
	})
}

func (d *departmentSession) departmentKBs() *gorm.DB {
	ids := make([]string, 0)
	for id, lib := range d.p.Libraries {
		if lib.Department == d.m.Department {
			ids = append(ids, id)
		}
	}
	return d.tx.Model(&types.KnowledgeBase{}).
		Joins("JOIN bank_access_libraries bl ON bl.tenant_id=knowledge_bases.tenant_id AND bl.kb_id=knowledge_bases.id").
		Where("knowledge_bases.tenant_id=? AND knowledge_bases.id IN ?", d.a.TenantID, ids)
}

func (d *departmentSession) library(id string) (types.KnowledgeBase, error) {
	var kb types.KnowledgeBase
	if !validIdentifier(id) {
		return kb, ErrInvalid
	}
	e := d.departmentKBs().Select("knowledge_bases.id, knowledge_bases.creator_id").Where("knowledge_bases.id=?", id).Take(&kb).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return kb, ErrDenied
	}
	if e != nil {
		return kb, ErrUnavailable
	}
	return kb, nil
}
func (d *departmentSession) canRename(creator string) bool {
	return creator == d.a.UserID || d.a.Role.HasPermission(types.TenantRoleAdmin)
}

func (d *departmentSession) members() ([]DepartmentMember, error) {
	out := []DepartmentMember{}
	ids := make([]string, 0)
	for user, m := range d.p.Members {
		if m.Active && m.Department == d.m.Department && user != d.a.UserID {
			ids = append(ids, user)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var found []struct{ UserID, Username string }
	e := d.tx.Model(&types.TenantMember{}).
		Joins("JOIN users u ON u.id=tenant_members.user_id AND u.is_active=? AND u.deleted_at IS NULL", true).
		Where("tenant_members.tenant_id=? AND tenant_members.status=? AND tenant_members.user_id IN ?", d.a.TenantID, types.TenantMemberStatusActive, ids).
		Select("tenant_members.user_id, u.username").Find(&found).Error
	if e != nil {
		return nil, ErrUnavailable
	}
	for _, m := range found {
		name := m.Username
		if strings.Contains(name, "@") {
			name = ""
		} // Email-style login identifiers are not display names.
		out = append(out, DepartmentMember{d.p.Members[m.UserID].EmployeeID, name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EmployeeID < out[j].EmployeeID })
	return out, nil
}

func (s *Service) DepartmentLibraries(ctx context.Context) (out DepartmentDirectory, err error) {
	err = s.inDepartment(ctx, nil, func(d *departmentSession) error {
		var rows []types.KnowledgeBase
		if e := d.departmentKBs().Select("knowledge_bases.id, knowledge_bases.name, knowledge_bases.creator_id").Order("knowledge_bases.name, knowledge_bases.id").Find(&rows).Error; e != nil {
			return ErrUnavailable
		}
		members, e := d.members()
		if e != nil {
			return e
		}
		out = DepartmentDirectory{Department: DepartmentView{d.m.Department, d.p.DepartmentLabels[d.m.Department]}, Revision: d.revision, Libraries: []DepartmentLibrary{}, Members: members}
		for _, r := range rows {
			out.Libraries = append(out.Libraries, DepartmentLibrary{r.ID, r.Name, d.canRename(r.CreatorID)})
		}
		return nil
	})
	return
}

func (s *Service) DepartmentReaders(ctx context.Context, id string) (out DepartmentReadAssignments, err error) {
	err = s.inDepartment(ctx, nil, func(d *departmentSession) error {
		if _, e := d.library(id); e != nil {
			return e
		}
		members, e := d.members()
		if e != nil {
			return e
		}
		out = DepartmentReadAssignments{d.revision, []string{}}
		for _, m := range members {
			if d.p.DepartmentReaders[id][m.EmployeeID] {
				out.EmployeeIDs = append(out.EmployeeIDs, m.EmployeeID)
			}
		}
		return nil
	})
	return
}

const (
	deptCreated = "department_kb_create"
	deptRenamed = "department_kb_rename"
	deptGrant   = "department_reader_grant"
	deptRevoke  = "department_reader_revoke"
)

func departmentEvent(kind string) bool {
	return kind == deptCreated || kind == deptRenamed || kind == deptGrant || kind == deptRevoke
}
func (d *departmentSession) save(id, kind string) (DepartmentChange, error) {
	if d.revision == math.MaxInt64 || !validPolicy(d.p) {
		return DepartmentChange{}, ErrInvalid
	}
	b, e := json.Marshal(d.p)
	if e != nil || len(b) > MaxPolicyBytes {
		return DepartmentChange{}, ErrInvalid
	}
	next := d.revision + 1
	q := d.tx.Table("bank_access_policies").Where("tenant_id=? AND revision=?", d.a.TenantID, d.revision).
		Updates(map[string]any{"revision": next, "policy_json": string(b)})
	if q.Error != nil {
		return DepartmentChange{}, ErrUnavailable
	}
	if q.RowsAffected != 1 {
		return DepartmentChange{}, ErrConflict
	}
	ev := Event{ID: uuid.NewString(), TenantID: d.a.TenantID, ActorID: d.a.UserID, KBID: id, Action: kind, Outcome: "allowed", Reason: "revision", PolicyRevision: next, OccurredAt: time.Now().UTC()}
	if d.tx.Create(&ev).Error != nil {
		return DepartmentChange{}, ErrUnavailable
	}
	return DepartmentChange{next, id}, nil
}

func departmentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ErrInvalid
	}
	return name, nil
}

// No caller can provide an existing KB ID or retrofit a populated KB. Until
// the transaction commits neither the empty native row nor its marker exists.
func (s *Service) CreateDepartmentLibrary(ctx context.Context, rev int64, name string, native NativeKBPreparer) (out DepartmentChange, err error) {
	name, err = departmentName(name)
	if err != nil {
		return
	}
	// Storage/model resolution may use a second DB query. Do not run it
	// while holding the SQLite connection or the policy write lock.
	actor, state, e := s.localSession(ctx)
	if e != nil {
		return out, e
	}
	if !permittedDepartmentAdmin(actor, state.value.Members[actor.UserID]) {
		return out, ErrDenied
	}
	if rev <= 0 {
		return out, ErrInvalid
	}
	if rev != state.revision {
		return out, ErrConflict
	}
	if native == nil {
		return out, ErrUnavailable
	}
	kb := types.KnowledgeBase{Name: name, ID: uuid.NewString(), TenantID: actor.TenantID, CreatorID: actor.UserID, Type: types.KnowledgeBaseTypeDocument}
	if e = native.PrepareKnowledgeBase(ctx, &kb); e != nil {
		return out, ErrUnavailable
	}
	err = s.inDepartment(ctx, &rev, func(d *departmentSession) error {
		if len(d.p.Libraries) >= MaxLibraries {
			return ErrInvalid
		}
		if kb.TenantID != d.a.TenantID || kb.CreatorID != d.a.UserID {
			return ErrDenied
		}
		if d.tx.Create(&kb).Error != nil {
			return ErrUnavailable
		}
		if d.tx.Table("bank_access_libraries").Create(map[string]any{"tenant_id": d.a.TenantID, "kb_id": kb.ID}).Error != nil {
			return ErrUnavailable
		}
		d.p.Libraries[kb.ID] = LibraryPolicy{Department: d.m.Department, Scope: Scope{Classification: Internal}}
		var e error
		out, e = d.save(kb.ID, deptCreated)
		return e
	})
	return
}

func (s *Service) RenameDepartmentLibrary(ctx context.Context, id string, rev int64, name string) (out DepartmentChange, err error) {
	name, err = departmentName(name)
	if err != nil {
		return
	}
	err = s.inDepartment(ctx, &rev, func(d *departmentSession) error {
		kb, e := d.library(id)
		if e != nil {
			return e
		}
		if !d.canRename(kb.CreatorID) {
			return ErrDenied
		}
		q := d.tx.Model(&types.KnowledgeBase{}).Where("id=? AND tenant_id=?", id, d.a.TenantID)
		if !d.a.Role.HasPermission(types.TenantRoleAdmin) {
			q = q.Where("creator_id=?", d.a.UserID)
		}
		q = q.Update("name", name)
		if q.Error != nil {
			return ErrUnavailable
		}
		if q.RowsAffected != 1 {
			return ErrConflict
		}
		out, e = d.save(id, deptRenamed)
		return e
	})
	return
}

func (s *Service) AssignDepartmentReader(ctx context.Context, id string, rev int64, employee string, on bool) (out DepartmentChange, err error) {
	if !validIdentifier(employee) {
		return out, ErrInvalid
	}
	err = s.inDepartment(ctx, &rev, func(d *departmentSession) error {
		if _, e := d.library(id); e != nil {
			return e
		}
		members, e := d.members()
		if e != nil {
			return e
		}
		found := false
		for _, m := range members {
			if m.EmployeeID == employee {
				found = true
				break
			}
		}
		if !found {
			return ErrDenied
		}
		if d.p.DepartmentReaders[id][employee] == on {
			out = DepartmentChange{d.revision, id}
			return nil
		}
		kind := deptRevoke
		if on {
			kind = deptGrant
			if d.p.DepartmentReaders == nil {
				d.p.DepartmentReaders = map[string]map[string]bool{}
			}
			if d.p.DepartmentReaders[id] == nil {
				d.p.DepartmentReaders[id] = map[string]bool{}
			}
			d.p.DepartmentReaders[id][employee] = true
		} else {
			delete(d.p.DepartmentReaders[id], employee)
			if len(d.p.DepartmentReaders[id]) == 0 {
				delete(d.p.DepartmentReaders, id)
			}
		}
		out, e = d.save(id, kind)
		return e
	})
	return
}
