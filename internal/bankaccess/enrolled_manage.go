package bankaccess

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type enrolledLibrary struct {
	KBID           string `json:"kb_id"`
	Name           string `json:"name"`
	DepartmentID   string `json:"department_id"`
	DepartmentName string `json:"department_name"`
}
type enrolledCatalog struct {
	Libraries   []enrolledLibrary `json:"libraries"`
	Departments []DepartmentView  `json:"departments"`
}
type enrolledPerson struct {
	UserID   string `json:"user_id"`
	Name     string `json:"name"`
	Assigned bool   `json:"assigned"`
}
type enrolledRoster struct {
	Revision   int64            `json:"revision"`
	Candidates []enrolledPerson `json:"candidates"`
}
type manager struct {
	departmentSession
	system bool
}

func (m *manager) permits(dept string) bool { return m.system || m.m.Department == dept }
func (s *Service) manager(ctx context.Context, create bool, f func(*manager) error) error {
	a, ok := ActorFromContext(ctx)
	if !ok {
		return ErrDenied
	}
	db, e := s.connection(ctx)
	if e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}
		var u struct {
			IsSystemAdmin bool
			Role          types.TenantRole
		}
		e := tx.Table("users u").Joins("JOIN tenant_members tm ON tm.user_id=u.id AND tm.tenant_id=? AND tm.status=? AND tm.deleted_at IS NULL", a.TenantID, types.TenantMemberStatusActive).
			Where("u.id=? AND u.tenant_id=? AND u.deleted_at IS NULL AND u.is_active=?", a.UserID, a.TenantID, true).Select("u.is_system_admin,tm.role").Clauses(lock).Take(&u).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if e != nil {
			return ErrUnavailable
		}
		if !u.Role.IsValid() {
			return ErrDenied
		}
		if u.Role.Level() < a.Role.Level() {
			a.Role = u.Role
		}
		var row policyRow
		e = tx.Table("bank_access_policies").Select("revision,policy_json").Where("tenant_id=?", a.TenantID).Clauses(lock).Take(&row).Error
		p := Policy{Members: map[string]Member{}, Libraries: map[string]LibraryPolicy{}}
		if errors.Is(e, gorm.ErrRecordNotFound) {
			if !u.IsSystemAdmin {
				return ErrDenied
			}
			if create {
				// A transaction can create the first marker/policy only in the actor's authorized partition.
				b, _ := json.Marshal(p)
				q := tx.Exec("INSERT INTO bank_access_policies (tenant_id,revision,policy_json) VALUES (?,?,?) ON CONFLICT (tenant_id) DO NOTHING", a.TenantID, 1, string(b))
				if q.Error != nil {
					return ErrUnavailable
				}
				if q.RowsAffected != 1 {
					return ErrConflict
				}
				row.Revision = 1
			}
		} else if e != nil {
			return ErrUnavailable
		} else {
			p, e = decodePolicy(row.PolicyJSON)
			if e != nil || row.Revision <= 0 {
				return ErrUnavailable
			}
		}
		m := manager{departmentSession{a: a, m: p.Members[a.UserID], p: p, revision: row.Revision, tx: tx}, u.IsSystemAdmin}
		if !m.system && !permittedDepartmentAdmin(a, m.m) {
			return ErrDenied
		}
		return f(&m)
	})
}
func (m *manager) department(id string) (DepartmentView, error) {
	d := DepartmentView{}
	if !validIdentifier(id) || !m.permits(id) {
		return d, ErrDenied
	}
	e := m.tx.Table("bank_departments").Select("id,name").Where("id=? AND enabled=?", id, true).Clauses(clause.Locking{Strength: "SHARE"}).Take(&d).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return d, ErrDenied
	}
	if e != nil {
		return d, ErrUnavailable
	}
	return d, nil
}
func (m *manager) libraryDept(kb string) (string, error) {
	l, ok := m.p.Libraries[kb]
	if !ok {
		return "", ErrDenied
	}
	d, e := m.department(l.Department)
	if e != nil {
		return "", e
	}
	var n int64
	q := m.tx.Table("knowledge_bases k").Joins("JOIN bank_access_libraries m ON m.tenant_id=k.tenant_id AND m.kb_id=k.id").
		Where("k.id=? AND k.tenant_id=? AND k.deleted_at IS NULL AND k.is_temporary=?", kb, m.a.TenantID, false).Count(&n)
	if q.Error != nil {
		return "", ErrUnavailable
	}
	if n != 1 {
		return "", ErrDenied
	}
	return d.ID, nil
}
func (s *Service) EnrolledCatalog(ctx context.Context) (enrolledCatalog, error) {
	out := enrolledCatalog{[]enrolledLibrary{}, []DepartmentView{}}
	e := s.manager(ctx, false, func(m *manager) error {
		q := m.tx.Table("bank_departments").Where("enabled=?", true)
		if !m.system {
			q = q.Where("id=?", m.m.Department)
		}
		if q.Select("id,name").Order("name,id").Find(&out.Departments).Error != nil {
			return ErrUnavailable
		}
		names := map[string]string{}
		for _, d := range out.Departments {
			names[d.ID] = d.Name
		}
		var rows []struct {
			KBID string
			Name string
		}
		if m.tx.Table("knowledge_bases k").Joins("JOIN bank_access_libraries m ON m.tenant_id=k.tenant_id AND m.kb_id=k.id").Where("k.tenant_id=? AND k.deleted_at IS NULL AND k.is_temporary=?", m.a.TenantID, false).Select("k.id AS kb_id,k.name").Order("k.name,k.id").Limit(MaxLibraries+1).Find(&rows).Error != nil || len(rows) > MaxLibraries {
			return ErrUnavailable
		}
		for _, k := range rows {
			d := m.p.Libraries[k.KBID].Department
			if name, ok := names[d]; ok {
				out.Libraries = append(out.Libraries, enrolledLibrary{k.KBID, k.Name, d, name})
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) CreateEnrolledLibrary(ctx context.Context, dept, name string, native NativeKBPreparer) (out DepartmentChange, e error) {
	name, e = departmentName(name)
	if e != nil {
		return
	}
	a, ok := ActorFromContext(ctx)
	if !ok {
		return out, ErrDenied
	}
	if native == nil {
		return out, ErrUnavailable
	}
	// Validate management before invoking any native preparer.
	e = s.manager(ctx, false, func(m *manager) error { _, err := m.department(dept); return err })
	if e != nil {
		return
	}
	kb := types.KnowledgeBase{ID: uuid.NewString(), Name: name, TenantID: a.TenantID, CreatorID: a.UserID, Type: types.KnowledgeBaseTypeDocument}
	if e = native.PrepareKnowledgeBase(ctx, &kb); e != nil {
		return out, ErrUnavailable
	}
	e = s.manager(ctx, true, func(m *manager) error {
		d, e := m.department(dept)
		if e != nil {
			return e
		}
		if !m.a.Role.HasPermission(types.TenantRoleContributor) || kb.TenantID != m.a.TenantID || kb.CreatorID != m.a.UserID {
			return ErrDenied
		}
		if len(m.p.Libraries) >= MaxLibraries {
			return ErrInvalid
		}
		if m.tx.Create(&kb).Error != nil || m.tx.Table("bank_access_libraries").Create(map[string]any{"tenant_id": m.a.TenantID, "kb_id": kb.ID}).Error != nil {
			return ErrUnavailable
		}
		m.p.Libraries[kb.ID] = LibraryPolicy{Department: dept, Scope: Scope{Classification: Internal}}
		if m.p.DepartmentLabels == nil {
			m.p.DepartmentLabels = map[string]string{}
		}
		m.p.DepartmentLabels[dept] = d.Name
		out, e = m.save(kb.ID, deptCreated)
		return e
	})
	return
}
func eligible(tx *gorm.DB, dept string, owner uint64) *gorm.DB {
	return tx.Table("bank_enrollments e").Joins("JOIN users u ON u.id=e.user_id AND u.deleted_at IS NULL AND u.is_active=?", true).
		Joins("JOIN tenant_members tm ON tm.user_id=u.id AND tm.tenant_id=u.tenant_id AND tm.status=? AND tm.deleted_at IS NULL", types.TenantMemberStatusActive).
		Where("e.status=? AND e.department_id=? AND u.tenant_id<>? AND u.is_system_admin=?", "approved", dept, owner, false)
}
func (s *Service) EnrolledReaders(ctx context.Context, id string) (out enrolledRoster, e error) {
	out.Candidates = []enrolledPerson{}
	e = s.manager(ctx, false, func(m *manager) error {
		dept, e := m.libraryDept(id)
		if e != nil {
			return e
		}
		out.Revision = m.revision
		return eligible(m.tx, dept, m.a.TenantID).Joins("LEFT JOIN bank_enrolled_readers g ON g.kb_id=? AND g.user_id=u.id AND g.department_id=e.department_id", id).
			Select("u.id AS user_id,u.username AS name,CASE WHEN g.user_id IS NULL THEN false ELSE true END AS assigned").Order("u.username,u.id").Find(&out.Candidates).Error
	})
	return
}
func (s *Service) AssignEnrolled(ctx context.Context, id, user string, assigned bool, revision int64) (out DepartmentChange, e error) {
	if !validIdentifier(user) || revision <= 0 {
		return out, ErrInvalid
	}
	e = s.manager(ctx, false, func(m *manager) error {
		dept, e := m.libraryDept(id)
		if e != nil {
			return e
		}
		if revision != m.revision {
			return ErrConflict
		}
		if user == m.a.UserID {
			return ErrDenied
		}
		action := deptRevoke
		var q *gorm.DB
		if assigned {
			// Pin the approved application, live account and its home membership until
			// the grant commits. A concurrent transfer must either invalidate the
			// grant by trigger or complete first and make this check fail.
			var person struct{ ID string }
			err := eligible(m.tx, dept, m.a.TenantID).Where("u.id=?", user).
				Select("u.id").Clauses(clause.Locking{Strength: "SHARE"}).Take(&person).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrDenied
			}
			if err != nil {
				return ErrUnavailable
			}
			q = m.tx.Exec("INSERT INTO bank_enrolled_readers (kb_id,user_id,department_id) VALUES (?,?,?) ON CONFLICT (kb_id,user_id) DO NOTHING", id, user, dept)
			action = deptGrant
		} else {
			q = m.tx.Exec("DELETE FROM bank_enrolled_readers WHERE kb_id=? AND user_id=? AND department_id=?", id, user, dept)
		}
		if q.Error != nil {
			return ErrUnavailable
		}
		if q.RowsAffected == 0 {
			out = DepartmentChange{m.revision, id}
			return nil
		}
		out, e = m.save(id, action)
		if e != nil {
			return e
		}
		return m.tx.Exec("INSERT INTO bank_reader_changes (id,owner_id,kb_id,actor_id,user_id,department_id,assigned,policy_revision,changed_at) VALUES (?,?,?,?,?,?,?,?,CURRENT_TIMESTAMP)", uuid.NewString(), m.a.TenantID, id, m.a.UserID, user, dept, assigned, out.Revision).Error
	})
	return
}
func registerEnrolled(g *gin.RouterGroup, s *Service, p NativeKBPreparer) {
	b := g.Group("/enrolled-libraries")
	b.GET("", func(c *gin.Context) { v, e := s.EnrolledCatalog(c.Request.Context()); bankReply(c, v, e) })
	b.POST("", func(c *gin.Context) {
		var x struct {
			DepartmentID string `json:"department_id"`
			Name         string `json:"name"`
		}
		if !strictBankJSON(c, &x, 4096) {
			return
		}
		v, e := s.CreateEnrolledLibrary(c.Request.Context(), x.DepartmentID, x.Name, p)
		bankReply(c, v, e)
	})
	b.GET("/:id/readers", func(c *gin.Context) {
		v, e := s.EnrolledReaders(c.Request.Context(), c.Param("id"))
		bankReply(c, v, e)
	})
	b.PUT("/:id/readers", func(c *gin.Context) {
		var x struct {
			UserID   string `json:"user_id"`
			Assigned *bool  `json:"assigned"`
			Revision int64  `json:"revision"`
		}
		if !strictBankJSON(c, &x, 4096) {
			return
		}
		if x.Assigned == nil {
			bankHTTPError(c, ErrInvalid)
			return
		}
		v, e := s.AssignEnrolled(c.Request.Context(), c.Param("id"), x.UserID, *x.Assigned, x.Revision)
		bankReply(c, v, e)
	})
}
