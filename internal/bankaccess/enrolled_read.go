// Synchronous, derived-only access for an individually assigned employee.
// The user's native caller/role/home partition are never rebound to the owner.
package bankaccess

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EnrolledScope struct {
	Owner        uint64
	KBID         string
	Name         string
	DepartmentID string
}

// readerSubject names a verified policy subject; unlike Actor it is not an authentication principal.
type readerSubject struct {
	UserID   string
	TenantID uint64
}

func subjectOf(a Actor) readerSubject { return readerSubject{a.UserID, a.TenantID} }
func grantRows(db *gorm.DB, a readerSubject, id string) *gorm.DB {
	q := db.Table("bank_enrolled_readers g").
		Joins("JOIN bank_access_libraries m ON m.kb_id=g.kb_id").
		Joins("JOIN knowledge_bases k ON k.id=m.kb_id AND k.tenant_id=m.tenant_id AND k.deleted_at IS NULL AND k.is_temporary=?", false).
		Joins("JOIN bank_enrollments e ON e.user_id=g.user_id AND e.department_id=g.department_id AND e.status=?", "approved").
		Joins("JOIN bank_departments d ON d.id=e.department_id AND d.enabled=?", true).
		Joins("JOIN users u ON u.id=g.user_id AND u.is_active=? AND u.deleted_at IS NULL", true).
		Joins("JOIN tenant_members tm ON tm.user_id=u.id AND tm.tenant_id=u.tenant_id AND tm.status=? AND tm.deleted_at IS NULL", types.TenantMemberStatusActive).
		Where("g.user_id=? AND u.tenant_id=? AND tm.role IN ? AND m.tenant_id<>?", a.UserID, a.TenantID, []types.TenantRole{types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner}, a.TenantID)
	if id != "" {
		q = q.Where("g.kb_id=?", id)
	}
	return q
}
func (s *Service) EnrolledScopes(ctx context.Context, id string) ([]EnrolledScope, error) {
	a, ok := ActorFromContext(ctx)
	if !ok || id != "" && !validIdentifier(id) {
		return nil, ErrDenied
	}
	db, e := s.connection(ctx)
	if e != nil {
		return nil, e
	}
	rows := []EnrolledScope{}
	e = grantRows(db, subjectOf(a), id).Select("m.tenant_id AS owner,g.kb_id,k.name,g.department_id").Order("g.kb_id").Limit(MaxLibraries + 1).Find(&rows).Error
	if e != nil || len(rows) > MaxLibraries {
		return nil, ErrUnavailable
	}
	return rows, nil
}

type EnrolledReceipt struct {
	actor  Actor
	r      Resource
	action Action
	rev    int64
	seal   *admissionSeal
}
type EnrolledDecision struct {
	Allowed  bool
	Revision int64
	Receipt  EnrolledReceipt
}

func enrolledAction(a Action) bool {
	return a == Catalog || a == ReadDerived || a == Search || a == Cite
}

type enrolledState struct {
	p     Policy
	rev   int64
	dept  string
	owner uint64
}

func enrolledSnapshot(tx *gorm.DB, a readerSubject, kb string) (enrolledState, error) {
	var row struct {
		Owner        uint64
		DepartmentID string
		Revision     int64
		PolicyJSON   string
	}
	// The grant, identity, department, membership, marker and policy must be
	// current in the very transaction that audits and releases the response.
	q := grantRows(tx, a, kb).Joins("JOIN bank_access_policies p ON p.tenant_id=m.tenant_id").
		Select("m.tenant_id AS owner,g.department_id,p.revision,p.policy_json").Clauses(clause.Locking{Strength: "SHARE"}).Take(&row)
	if errors.Is(q.Error, gorm.ErrRecordNotFound) {
		return enrolledState{}, ErrDenied
	}
	if q.Error != nil || row.Revision < 1 {
		return enrolledState{}, ErrUnavailable
	}
	p, e := decodePolicy(row.PolicyJSON)
	if e != nil {
		return enrolledState{}, ErrUnavailable
	}
	if p.Libraries[kb].Department != row.DepartmentID {
		return enrolledState{}, ErrDenied
	}
	return enrolledState{p, row.Revision, row.DepartmentID, row.Owner}, nil
}
func (st enrolledState) allows(a readerSubject, r Resource, op Action) bool {
	return enrolledAction(op) && requestedResourceOK(r, op) && st.scopesAllow(a, r, op, false)
}

// Sharing is evaluated independently. Onward disclosure requires a positive library-level share allow, even if the employee can read in the browser.
func (st enrolledState) scopesAllow(a readerSubject, r Resource, op Action, requireLibrary bool) bool {
	if r.TenantID != st.owner || !r.NativeAllowed {
		return false
	}
	lib, ok := st.p.Libraries[r.KBID]
	if !ok || lib.Department != st.dept {
		return false
	}
	dir, known := st.p.Members[a.UserID]
	if known && (!dir.Active || dir.Department != st.dept) {
		return false
	}
	if !known {
		dir = Member{Active: true, Department: st.dept, Clearance: Internal}
	}
	scopes := []Scope{st.p.Space, lib.Scope}
	if r.DocID != "" {
		if len(lib.Folders) > 0 && !r.FolderKnown {
			return false
		}
		for _, path := range folderAncestors(r.FolderID) {
			if v, ok := lib.Folders[path]; ok {
				scopes = append(scopes, v)
			}
		}
		if d, ok := lib.Documents[r.DocID]; ok {
			scopes = append(scopes, d.Scope)
			if v, ok := d.Versions[r.Version]; ok {
				scopes = append(scopes, v)
			}
		}
	}
	now := time.Now().UTC()
	for i, v := range scopes {
		// With no trusted group/position/employee identifier, an identity-specific
		// deny rule cannot safely be dismissed as "does not match".
		if !known {
			for _, rule := range v.Rules {
				if rule.Action == op && rule.Effect == "deny" && rule.Subject.Kind != "department" {
					return false
				}
			}
		}
		if !scopeAt(v, dir, false, requireLibrary && i == 1, op, now).allows() {
			return false
		}
	}
	return true
}
func folderAncestors(path string) []string {
	if path == "" {
		return nil
	}
	paths := []string{}
	for i := range path {
		if path[i] == '/' {
			paths = append(paths, path[:i])
		}
	}
	return append(paths, path)
}
func (s *Service) DecideEnrolled(ctx context.Context, kb string, rs []Resource, op Action) ([]EnrolledDecision, error) {
	a, ok := ActorFromContext(ctx)
	if !ok || !enrolledAction(op) || !validIdentifier(kb) || len(rs) > 12000 {
		return nil, ErrDenied
	}
	db, e := s.connection(ctx)
	if e != nil {
		return nil, e
	}
	answers := make([]EnrolledDecision, len(rs))
	e = db.Transaction(func(tx *gorm.DB) error {
		st, e := enrolledSnapshot(tx, subjectOf(a), kb)
		if errors.Is(e, ErrDenied) {
			return nil
		}
		if e != nil {
			return e
		}
		for i, r := range rs {
			if r.KBID != kb {
				return ErrDenied
			}
			if st.allows(subjectOf(a), r, op) {
				answers[i] = EnrolledDecision{true, st.rev, EnrolledReceipt{a, r, op, st.rev, requestSeal(ctx)}}
			}
		}
		return nil
	})
	return answers, e
}
func (s *Service) ReleaseEnrolled(ctx context.Context, items []EnrolledReceipt) error {
	if len(items) == 0 {
		return nil
	}
	if len(items) > maxReceiptBatch {
		return ErrInvalid
	}
	a, ok := ActorFromContext(ctx)
	if !ok {
		return ErrDenied
	}
	db, e := s.connection(ctx)
	if e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		states := map[string]enrolledState{}
		events := []Event{}
		for _, x := range items {
			if x.actor != a || x.seal != requestSeal(ctx) || x.seal == nil {
				return ErrDenied
			}
			st, seen := states[x.r.KBID]
			if !seen {
				st, e = enrolledSnapshot(tx, subjectOf(a), x.r.KBID)
				if e != nil {
					return e
				}
				states[x.r.KBID] = st
			}
			if x.rev != st.rev || !st.allows(subjectOf(a), x.r, x.action) {
				return ErrDenied
			}
			events = append(events, Event{ID: uuid.NewString(), TenantID: st.owner, ActorID: a.UserID, KBID: x.r.KBID, DocID: x.r.DocID, Action: string(x.action), Outcome: "allowed", Reason: "explicit_enrolled_read", PolicyRevision: x.rev, ResourceVersion: x.r.Version, OccurredAt: time.Now().UTC()})
		}
		return tx.CreateInBatches(&events, 40).Error
	})
}
