package bankenrollment

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var (
	ErrSetupLocked = errors.New("请联系部署管理员启用首次设置")
	ErrDepartment  = errors.New("请选择当前在用的部门")
	ErrApplication = errors.New("申请状态已变更，请刷新")
	ErrDuplicate   = errors.New("该账号已有登记，请登录或联系管理员")
	ErrForbidden   = errors.New("无管理权限")
	ErrName        = errors.New("部门名称必须为 1 至 80 个字符且不能重复")
)

type Policy struct {
	Stage       string                    `json:"stage"`
	Departments []types.BankDepartmentRef `json:"departments"`
}

type Department struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

func (Department) TableName() string { return "bank_departments" }

type Application struct {
	ID             string    `json:"id"`
	Username       string    `json:"username"`
	Email          string    `json:"email"`
	DepartmentID   string    `json:"department_id"`
	DepartmentName string    `json:"department_name"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

type Store struct {
	DB              *gorm.DB
	AllowFirstAdmin bool
	// CreatePartition uses native tenant and storage provisioning with the supplied transaction.
	CreatePartition func(context.Context, *gorm.DB, string) (uint64, error)
}

func stage(db *gorm.DB, allow bool) (string, error) {
	var row struct {
		Initialized bool
		HasUsers    bool
	}
	r := db.Raw("SELECT initialized, EXISTS (SELECT 1 FROM users) AS has_users FROM bank_installation WHERE id=1").Scan(&row)
	if r.Error != nil {
		return "", r.Error
	}
	if r.RowsAffected != 1 {
		return "", gorm.ErrRecordNotFound
	}
	if row.Initialized || row.HasUsers {
		return "employee", nil
	}
	if allow {
		return "first_admin", nil
	}
	return "setup_locked", nil
}

func (s *Store) Policy(ctx context.Context) (Policy, error) {
	p := Policy{Departments: []types.BankDepartmentRef{}}
	db := s.DB.WithContext(ctx)
	var err error
	p.Stage, err = stage(db, s.AllowFirstAdmin)
	if err != nil || p.Stage != "employee" {
		return p, err
	}
	err = db.Table("bank_departments").Where("enabled=?", true).Select("id,name").Order("name,id").Scan(&p.Departments).Error
	return p, err
}

// Taking the installation write lock first works for both PostgreSQL and SQLite.
// The predicate is rechecked inside the transaction; this is not a check-then-create admin.
func (s *Store) write(ctx context.Context, f func(*gorm.DB) error) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := tx.Exec("UPDATE bank_installation SET initialized=initialized WHERE id=1")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return f(tx)
	})
}

func declaredDepartment(tx *gorm.DB, id string) error {
	if id == "" {
		return ErrDepartment
	}
	var n int64
	err := tx.Model(&Department{}).Where("id=? AND enabled=?", id, true).Count(&n).Error
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrDepartment
	}
	return nil
}

func existingAccount(db *gorm.DB, name, email string) error {
	var n int64
	if err := db.Table("users").Where("lower(email)=lower(?) OR lower(username)=lower(?)", email, name).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return ErrDuplicate
	}
	return nil
}

// Register returns either an active first administrator or a receipt with no native account or tokens.
func (s *Store) Register(ctx context.Context, req types.RegisterRequest) (string, error) {
	pw, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	outcome := "pending"
	err = s.write(ctx, func(tx *gorm.DB) error {
		st, err := stage(tx, s.AllowFirstAdmin)
		if err != nil {
			return err
		}
		switch st {
		case "setup_locked":
			return ErrSetupLocked
		case "first_admin":
			if req.DepartmentID != "" {
				return ErrDepartment
			}
			if _, err := s.createUser(ctx, tx, req.Username, req.Email, string(pw), true); err != nil {
				return err
			}
			outcome = "first_admin"
			return tx.Exec("UPDATE bank_installation SET initialized=? WHERE id=1", true).Error
		default:
			if err := declaredDepartment(tx, req.DepartmentID); err != nil {
				return err
			}
			if err := existingAccount(tx, req.Username, req.Email); err != nil {
				return err
			}
			var n int64
			if err := tx.Table("bank_enrollments").Where("status='pending' AND (lower(email)=lower(?) OR lower(username)=lower(?))", req.Email, req.Username).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return ErrDuplicate
			}
			return tx.Exec("INSERT INTO bank_enrollments(id,username,email,department_id,status,password_hash,created_at) VALUES(?,?,?,?,'pending',?,?)", uuid.NewString(), req.Username, req.Email, req.DepartmentID, string(pw), time.Now().UTC()).Error
		}
	})
	return outcome, err
}

func (s *Store) createUser(ctx context.Context, tx *gorm.DB, name, email, hash string, admin bool) (string, error) {
	if err := existingAccount(tx, name, email); err != nil {
		return "", err
	}
	tid, err := s.CreatePartition(ctx, tx, name)
	if err != nil {
		return "", err
	}
	if tid == 0 {
		return "", errors.New("private partition unavailable")
	}
	u := types.User{ID: uuid.NewString(), Username: name, Email: email, PasswordHash: hash, TenantID: tid, IsActive: true, IsSystemAdmin: admin}
	if err = tx.Create(&u).Error; err != nil {
		return "", err
	}
	role := types.TenantRoleContributor
	if admin {
		role = types.TenantRoleOwner
	}
	err = tx.Create(&types.TenantMember{UserID: u.ID, TenantID: tid, Role: role, Status: types.TenantMemberStatusActive, JoinedAt: time.Now().UTC()}).Error
	return u.ID, err
}

// admin resolves the current human against the live user record. Using the
// same row lock in mutations serializes decisions with native admin demotion.
func admin(tx *gorm.DB, uid string, lock bool) error {
	q := tx.Table("users").Where("id=? AND is_active=? AND is_system_admin=? AND deleted_at IS NULL", uid, true, true)
	if lock {
		r := q.UpdateColumn("is_system_admin", true)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrForbidden
		}
		return nil
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return ErrForbidden
	}
	return nil
}
func (s *Store) Departments(ctx context.Context, actor string) ([]Department, error) {
	db := s.DB.WithContext(ctx)
	rows := []Department{}
	if err := admin(db, actor, false); err != nil {
		return nil, err
	}
	err := db.Order("name,id").Find(&rows).Error
	return rows, err
}
func (s *Store) AddDepartment(ctx context.Context, actor, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return ErrName
	}
	return s.write(ctx, func(tx *gorm.DB) error {
		if err := admin(tx, actor, true); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&Department{}).Where("name=?", name).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return ErrName
		}
		return tx.Create(&Department{ID: uuid.NewString(), Name: name, Enabled: true}).Error
	})
}
func (s *Store) SetEnabled(ctx context.Context, actor, id string, enabled bool) error {
	return s.write(ctx, func(tx *gorm.DB) error {
		if err := admin(tx, actor, true); err != nil {
			return err
		}
		r := tx.Model(&Department{}).Where("id=?", id).Update("enabled", enabled)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDepartment
		}
		return nil
	})
}
func (s *Store) Pending(ctx context.Context, actor string) ([]Application, error) {
	db := s.DB.WithContext(ctx)
	if err := admin(db, actor, false); err != nil {
		return nil, err
	}
	rows := []Application{}
	err := db.Table("bank_enrollments e").Joins("JOIN bank_departments d ON d.id=e.department_id").Where("e.status='pending'").Select("e.id,e.username,e.email,e.department_id,d.name AS department_name,e.status,e.created_at").Order("e.created_at,e.id").Scan(&rows).Error
	return rows, err
}
func (s *Store) Decide(ctx context.Context, actor, id string, approve bool) error {
	return s.write(ctx, func(tx *gorm.DB) error {
		if err := admin(tx, actor, true); err != nil {
			return err
		}
		var row struct {
			Username     string
			Email        string
			DepartmentID string
			PasswordHash string
		}
		r := tx.Table("bank_enrollments").Select("username,email,department_id,password_hash").Where("id=? AND status='pending'", id).Take(&row)
		if errors.Is(r.Error, gorm.ErrRecordNotFound) {
			return ErrApplication
		}
		if r.Error != nil {
			return r.Error
		}
		next := "rejected"
		var userID *string
		if approve {
			if err := declaredDepartment(tx, row.DepartmentID); err != nil {
				return err
			}
			uid, err := s.createUser(ctx, tx, row.Username, row.Email, row.PasswordHash, false)
			if err != nil {
				return err
			}
			userID = &uid
			next = "approved"
		}
		return tx.Exec("UPDATE bank_enrollments SET status=?, password_hash='', user_id=?,decided_by=?,decided_at=? WHERE id=?", next, userID, actor, time.Now().UTC(), id).Error
	})
}
