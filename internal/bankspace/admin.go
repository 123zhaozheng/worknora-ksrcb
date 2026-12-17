package bankspace

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Me struct {
	UserID                  string `json:"user_id"`
	Name                    string `json:"name"`
	Email                   string `json:"email"`
	Department              *Dept  `json:"department"`
	IsSystemAdmin           bool   `json:"is_system_admin"`
	AdministeredDepartments []Dept `json:"administered_departments"`
	PendingApprovals        int    `json:"pending_approvals"`
}

// Me answers GET /me.
func (s *Service) Me(ctx context.Context, actor Actor) (*Me, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := &Me{UserID: v.ID, Name: v.Name, Email: v.Email, Department: v.Dept, IsSystemAdmin: v.SystemAdmin, AdministeredDepartments: []Dept{}}
	for _, d := range v.Admin {
		out.AdministeredDepartments = append(out.AdministeredDepartments, d.Dept)
	}
	if out.PendingApprovals, err = s.pendingCount(db, v); err != nil {
		return nil, err
	}
	return out, nil
}

type DirectoryUser struct {
	UserID         string `json:"user_id"`
	Name           string `json:"name"`
	Email          string `json:"email"`
	DepartmentName string `json:"department_name,omitempty"`
}

func likePattern(q string) string {
	q = strings.ToLower(strings.TrimSpace(q))
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(q) + "%"
}

// DirectoryUsers answers GET /directory/users (active people only).
func (s *Service) DirectoryUsers(ctx context.Context, actor Actor, q string, limit int) ([]DirectoryUser, error) {
	db, _, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var rows []struct {
		ID             string
		Username       string
		Email          string
		DepartmentName *string
	}
	query := db.Table("users u").Joins("LEFT JOIN bank_members m ON m.user_id=u.id").Joins("LEFT JOIN bank_departments d ON d.id=m.department_id").
		Where("u.is_active=? AND u.deleted_at IS NULL", true)
	if strings.TrimSpace(q) != "" {
		p := likePattern(q)
		query = query.Where("(LOWER(u.username) LIKE ? ESCAPE '!' OR LOWER(u.email) LIKE ? ESCAPE '!')", p, p)
	}
	if err := query.Select("u.id, u.username, u.email, d.name AS department_name").Order("u.username").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]DirectoryUser, 0, len(rows))
	for _, r := range rows {
		x := DirectoryUser{UserID: r.ID, Name: r.Username, Email: r.Email}
		if r.DepartmentName != nil {
			x.DepartmentName = *r.DepartmentName
		}
		out = append(out, x)
	}
	return out, nil
}

type DirectoryDepartment struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	MemberCount int64    `json:"member_count"`
	Admins      []Person `json:"admins"`
}

type AdminDepartment struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Enabled     bool     `json:"enabled"`
	MemberCount int64    `json:"member_count"`
	Admins      []Person `json:"admins"`
}

func departmentRows(db *gorm.DB, enabledOnly bool, ids ...string) ([]AdminDepartment, error) {
	var rows []struct {
		ID      string
		Name    string
		Enabled bool
	}
	q := db.Table("bank_departments").Select("id, name, enabled")
	if enabledOnly {
		q = q.Where("enabled=?", true)
	}
	if len(ids) > 0 {
		q = q.Where("id IN ?", ids)
	}
	if err := q.Order("name, id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	var admins []struct {
		DepartmentID string
		UserID       string
		Username     string
	}
	if err := db.Table("bank_department_admins a").Joins("JOIN users u ON u.id=a.user_id AND u.deleted_at IS NULL").
		Select("a.department_id, a.user_id, u.username").Order("u.username").Scan(&admins).Error; err != nil {
		return nil, err
	}
	var counts []struct {
		DepartmentID string
		N            int64
	}
	if err := db.Table("bank_members m").Joins("JOIN users u ON u.id=m.user_id").Where("u.is_active=? AND u.deleted_at IS NULL", true).
		Select("m.department_id, COUNT(*) AS n").Group("m.department_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	n := map[string]int64{}
	for _, c := range counts {
		n[c.DepartmentID] = c.N
	}
	byDept := map[string][]Person{}
	for _, a := range admins {
		byDept[a.DepartmentID] = append(byDept[a.DepartmentID], Person{UserID: a.UserID, Name: a.Username})
	}
	out := make([]AdminDepartment, 0, len(rows))
	for _, r := range rows {
		list := byDept[r.ID]
		if list == nil {
			list = []Person{}
		}
		out = append(out, AdminDepartment{ID: r.ID, Name: r.Name, Enabled: r.Enabled, MemberCount: n[r.ID], Admins: list})
	}
	return out, nil
}

// DirectoryDepartments answers GET /directory/departments (enabled only).
func (s *Service) DirectoryDepartments(ctx context.Context, actor Actor) ([]DirectoryDepartment, error) {
	db, _, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := departmentRows(db, true)
	if err != nil {
		return nil, err
	}
	out := make([]DirectoryDepartment, 0, len(rows))
	for _, r := range rows {
		out = append(out, DirectoryDepartment{ID: r.ID, Name: r.Name, MemberCount: r.MemberCount, Admins: r.Admins})
	}
	return out, nil
}

// systemAdmin re-reads the live system administrator flag.
func (s *Service) systemAdmin(db *gorm.DB, actor Actor) (*viewer, error) {
	v, err := loadViewer(db, actor.UserID)
	if err != nil {
		return nil, err
	}
	if !v.SystemAdmin || v.TenantID != actor.TenantID {
		return nil, forbidden("此操作需要系统管理员权限")
	}
	return v, nil
}

// Settings answers GET /admin/settings.
func (s *Service) Settings(ctx context.Context, actor Actor) (*Settings, error) {
	db := s.db.WithContext(ctx)
	if _, err := s.systemAdmin(db, actor); err != nil {
		return nil, err
	}
	out, err := loadSettings(db)
	return &out, err
}

// SaveSettings answers PUT /admin/settings.
func (s *Service) SaveSettings(ctx context.Context, actor Actor, in Settings) (*Settings, error) {
	if !in.valid() {
		return nil, invalid("设置项取值无效")
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		values := map[string]any{"registration_requires_approval": in.RegistrationRequiresApproval, "approver_rule": in.ApproverRule,
			"escalate_after_days": in.EscalateAfterDays, "plaza_max_level": string(in.PlazaMaxLevel), "plaza_watermark": in.PlazaWatermark,
			"department_default_level": string(in.DepartmentDefaultLevel), "updated_at": s.now().UTC(), "updated_by": actor.UserID}
		x := tx.Table("bank_settings").Where("id=1").Updates(values)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected == 0 {
			values["id"] = 1
			return tx.Table("bank_settings").Create(values).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &in, nil
}

// AdminDepartments answers GET /admin/departments (all departments).
func (s *Service) AdminDepartments(ctx context.Context, actor Actor) ([]AdminDepartment, error) {
	db := s.db.WithContext(ctx)
	if _, err := s.systemAdmin(db, actor); err != nil {
		return nil, err
	}
	return departmentRows(db, false)
}

func departmentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", invalid("部门名称必须为 1 至 80 个字符")
	}
	return name, nil
}

func (s *Service) oneDepartment(ctx context.Context, id string) (*AdminDepartment, error) {
	rows, err := departmentRows(s.db.WithContext(ctx), false, id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

// AddDepartment answers POST /admin/departments.
func (s *Service) AddDepartment(ctx context.Context, actor Actor, name string) (*AdminDepartment, error) {
	name, err := departmentName(name)
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		var n int64
		if err := tx.Table("bank_departments").Where("name=?", name).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return conflict("部门名称已存在")
		}
		return tx.Exec("INSERT INTO bank_departments(id,name,enabled) VALUES(?,?,?)", id, name, true).Error
	})
	if err != nil {
		return nil, err
	}
	return s.oneDepartment(ctx, id)
}

// UpdateDepartment answers PATCH /admin/departments/:id.
func (s *Service) UpdateDepartment(ctx context.Context, actor Actor, id string, name *string, enabled *bool) (*AdminDepartment, error) {
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		dept, err := loadDepartment(tx, id)
		if err != nil {
			return err
		}
		values := map[string]any{}
		if name != nil {
			n, err := departmentName(*name)
			if err != nil {
				return err
			}
			var dup int64
			if err := tx.Table("bank_departments").Where("name=? AND id<>?", n, id).Count(&dup).Error; err != nil {
				return err
			}
			if dup > 0 {
				return conflict("部门名称已存在")
			}
			values["name"] = n
			if dept.TenantID != nil {
				if err := tx.Table("tenants").Where("id=?", *dept.TenantID).Update("name", n+"·部门空间").Error; err != nil {
					return err
				}
			}
		}
		if enabled != nil {
			values["enabled"] = *enabled
		}
		if len(values) == 0 {
			return nil
		}
		return tx.Table("bank_departments").Where("id=?", id).Updates(values).Error
	})
	if err != nil {
		return nil, err
	}
	return s.oneDepartment(ctx, id)
}

// SetDepartmentAdmins answers PUT /admin/departments/:id/admins.
func (s *Service) SetDepartmentAdmins(ctx context.Context, actor Actor, id string, users []string) (*AdminDepartment, error) {
	if len(users) > 50 {
		return nil, invalid("部门管理员最多 50 人")
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		if _, err := loadDepartment(tx, id); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, u := range users {
			if seen[u] {
				continue
			}
			seen[u] = true
			var n int64
			if err := tx.Table("users").Where("id=? AND is_active=? AND deleted_at IS NULL", u, true).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return invalid("部门管理员必须是在职用户")
			}
		}
		if err := tx.Exec("DELETE FROM bank_department_admins WHERE department_id=?", id).Error; err != nil {
			return err
		}
		for u := range seen {
			if err := tx.Exec("INSERT INTO bank_department_admins(department_id,user_id) VALUES(?,?)", id, u).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.oneDepartment(ctx, id)
}

type AdminMember struct {
	UserID            string    `json:"user_id"`
	Name              string    `json:"name"`
	Email             string    `json:"email"`
	Department        *Dept     `json:"department"`
	IsSystemAdmin     bool      `json:"is_system_admin"`
	IsDepartmentAdmin bool      `json:"is_department_admin"`
	Active            bool      `json:"active"`
	CreatedAt         time.Time `json:"created_at"`
}

type memberRow struct {
	ID                string
	Username          string
	Email             string
	IsSystemAdmin     bool
	IsActive          bool
	CreatedAt         time.Time
	DepartmentID      *string
	DepartmentName    *string
	IsDepartmentAdmin bool
}

func membersQuery(db *gorm.DB) *gorm.DB {
	return db.Table("users u").Joins("LEFT JOIN bank_members m ON m.user_id=u.id").Joins("LEFT JOIN bank_departments d ON d.id=m.department_id").
		Where("u.deleted_at IS NULL")
}

func (r memberRow) view() AdminMember {
	out := AdminMember{UserID: r.ID, Name: r.Username, Email: r.Email, IsSystemAdmin: r.IsSystemAdmin, IsDepartmentAdmin: r.IsDepartmentAdmin,
		Active: r.IsActive, CreatedAt: r.CreatedAt}
	if r.DepartmentID != nil && r.DepartmentName != nil {
		out.Department = &Dept{ID: *r.DepartmentID, Name: *r.DepartmentName}
	}
	return out
}

const memberIsDeptAdmin = "EXISTS (SELECT 1 FROM bank_department_admins a WHERE a.user_id=u.id)"
const memberColumns = "u.id, u.username, u.email, u.is_system_admin, u.is_active, u.created_at, d.id AS department_id, d.name AS department_name, " +
	memberIsDeptAdmin + " AS is_department_admin"

type AdminMemberQuery struct {
	Q, DepartmentID, Roles, Status string
	Page, PageSize                 int
}

// Role chips are a union. Use EXISTS rather than joining appointments: a
// person who manages multiple departments must still count as a single row.
func (q AdminMemberQuery) filter(db *gorm.DB) (*gorm.DB, error) {
	x := membersQuery(db)
	if strings.TrimSpace(q.Q) != "" {
		p := likePattern(q.Q)
		x = x.Where("(LOWER(u.username) LIKE ? ESCAPE '!' OR LOWER(u.email) LIKE ? ESCAPE '!')", p, p)
	}
	if q.DepartmentID != "" {
		x = x.Where("m.department_id=?", q.DepartmentID)
	}
	switch q.Status {
	case "":
	case "active", "inactive":
		x = x.Where("u.is_active=?", q.Status == "active")
	default:
		return nil, invalid("在职状态不正确")
	}
	if q.Roles != "" {
		var anyRole []string
		roles := strings.SplitN(q.Roles, ",", 4)
		if len(roles) > 3 {
			return nil, invalid("成员角色不正确")
		}
		for _, role := range roles {
			switch role {
			case "system":
				anyRole = append(anyRole, "u.is_system_admin = TRUE")
			case "department":
				anyRole = append(anyRole, memberIsDeptAdmin)
			case "member":
				anyRole = append(anyRole, "(COALESCE(u.is_system_admin, FALSE) = FALSE AND NOT "+memberIsDeptAdmin+")")
			default:
				return nil, invalid("成员角色不正确")
			}
		}
		x = x.Where("(" + strings.Join(anyRole, " OR ") + ")")
	}
	return x, nil
}

// AdminMembers answers GET /admin/members.
func (s *Service) AdminMembers(ctx context.Context, actor Actor, q AdminMemberQuery) (*Paged[AdminMember], error) {
	db := s.db.WithContext(ctx)
	if _, err := s.systemAdmin(db, actor); err != nil {
		return nil, err
	}
	page, size := q.Page, q.PageSize
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 20
	}
	filtered, err := q.filter(db)
	if err != nil {
		return nil, err
	}
	var total int64
	if err := filtered.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []memberRow
	if err := filtered.Select(memberColumns).Order("u.created_at DESC, u.id").Limit(size).Offset((page - 1) * size).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &Paged[AdminMember]{Total: total, Items: make([]AdminMember, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, r.view())
	}
	return out, nil
}

// UpdateMember answers PATCH /admin/members/:user_id.
func (s *Service) UpdateMember(ctx context.Context, actor Actor, user string, department *string, active *bool) (*AdminMember, error) {
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		var n int64
		if err := tx.Table("users").Where("id=? AND deleted_at IS NULL", user).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		if department != nil {
			dept, err := loadDepartment(tx, *department)
			if errors.Is(err, ErrNotFound) {
				return invalid("部门不存在")
			}
			if err != nil {
				return err
			}
			if !dept.Enabled {
				return invalid("部门已停用")
			}
			x := tx.Exec("UPDATE bank_members SET department_id=? WHERE user_id=?", dept.ID, user)
			if x.Error != nil {
				return x.Error
			}
			if x.RowsAffected == 0 {
				if err := tx.Exec("INSERT INTO bank_members(user_id,department_id,joined_at) VALUES(?,?,?)", user, dept.ID, s.now().UTC()).Error; err != nil {
					return err
				}
			}
		}
		if active != nil {
			if !*active && user == actor.UserID {
				return invalid("不能停用自己的账号")
			}
			if err := tx.Table("users").Where("id=?", user).Update("is_active", *active).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var row memberRow
	r := membersQuery(s.db.WithContext(ctx)).Where("u.id=?", user).Select(memberColumns).Limit(1).Scan(&row)
	if r.Error != nil {
		return nil, r.Error
	}
	v := row.view()
	return &v, nil
}
