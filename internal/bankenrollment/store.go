package bankenrollment

import (
	"context"
	"errors"
	"time"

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
)

// Approver kinds of docs/bank/space-sharing-contract.md §1.4.
const (
	ApproverDepartmentAdmin = "department_admin"
	ApproverSystemAdmin     = "system_admin"
)

// Policy is the legacy /auth/config projection of the registration stage.
type Policy struct {
	Stage       string                    `json:"stage"`
	Departments []types.BankDepartmentRef `json:"departments"`
}

// Options is GET /api/v1/bank/registration/options.
type Options struct {
	Stage            string             `json:"stage"`
	RequiresApproval bool               `json:"requires_approval"`
	Departments      []OptionDepartment `json:"departments"`
}

type OptionDepartment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	HasAdmin bool   `json:"has_admin"`
}

type Approver struct {
	Kind           string `json:"kind"`
	DepartmentName string `json:"department_name,omitempty"`
}

// Outcome is the body of a bank registration reply (besides success).
type Outcome struct {
	Status        string    `json:"registration_status"`
	ApplicationID string    `json:"application_id,omitempty"`
	Approver      *Approver `json:"approver,omitempty"`
}

// ApplicationStatus is the public, unauthenticated status of one application.
type ApplicationStatus struct {
	ID             string     `json:"id"`
	Status         string     `json:"status"`
	Username       string     `json:"username"`
	DepartmentName string     `json:"department_name"`
	Approver       Approver   `json:"approver"`
	CreatedAt      time.Time  `json:"created_at"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	Comment        string     `json:"comment,omitempty"`
}

type Store struct {
	DB              *gorm.DB
	AllowFirstAdmin bool
	// CreatePartition uses native tenant and storage provisioning with the
	// supplied transaction. The name is the complete native tenant name.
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

// Options reports what the public registration form may offer.
func (s *Store) Options(ctx context.Context) (Options, error) {
	db := s.DB.WithContext(ctx)
	o := Options{Departments: []OptionDepartment{}}
	var err error
	if o.Stage, err = stage(db, s.AllowFirstAdmin); err != nil {
		return o, err
	}
	if o.RequiresApproval, _, err = Rules(db); err != nil {
		return o, err
	}
	if o.Stage != "employee" {
		return o, nil
	}
	err = db.Raw(`SELECT d.id AS id, d.name AS name, EXISTS (SELECT 1 FROM bank_department_admins a JOIN users u ON u.id=a.user_id
		WHERE a.department_id=d.id AND u.is_active=? AND u.deleted_at IS NULL) AS has_admin
		FROM bank_departments d WHERE d.enabled=? ORDER BY d.name, d.id`, true, true).Scan(&o.Departments).Error
	return o, err
}

// Rules reads the registration settings; a missing settings row keeps the
// fail-safe defaults (approval required, department admins first).
func Rules(db *gorm.DB) (requiresApproval bool, approverRule string, err error) {
	var row struct {
		RegistrationRequiresApproval bool
		ApproverRule                 string
	}
	r := db.Raw("SELECT registration_requires_approval, approver_rule FROM bank_settings WHERE id=1").Scan(&row)
	if r.Error != nil {
		return false, "", r.Error
	}
	if r.RowsAffected == 0 {
		return true, "department_first", nil
	}
	if row.ApproverRule == "" {
		row.ApproverRule = "department_first"
	}
	return row.RegistrationRequiresApproval, row.ApproverRule, nil
}

// ActiveDepartmentAdmins counts live department administrators.
func ActiveDepartmentAdmins(db *gorm.DB, departmentID string) (int64, error) {
	var n int64
	err := db.Table("bank_department_admins a").Joins("JOIN users u ON u.id=a.user_id").
		Where("a.department_id=? AND u.is_active=? AND u.deleted_at IS NULL", departmentID, true).Count(&n).Error
	return n, err
}

// RegistrationApprover routes a registration application (contract §1.4).
func RegistrationApprover(db *gorm.DB, departmentID string) (Approver, error) {
	_, rule, err := Rules(db)
	if err != nil {
		return Approver{}, err
	}
	if rule == "department_first" {
		n, err := ActiveDepartmentAdmins(db, departmentID)
		if err != nil {
			return Approver{}, err
		}
		if n > 0 {
			var name string
			if err := db.Table("bank_departments").Select("name").Where("id=?", departmentID).Row().Scan(&name); err != nil {
				return Approver{}, err
			}
			return Approver{Kind: ApproverDepartmentAdmin, DepartmentName: name}, nil
		}
	}
	return Approver{Kind: ApproverSystemAdmin}, nil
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
	err := tx.Table("bank_departments").Where("id=? AND enabled=?", id, true).Count(&n).Error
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

// AddMember records the department affiliation of an activated account.
func AddMember(tx *gorm.DB, userID, departmentID string, at time.Time) error {
	return tx.Exec("INSERT INTO bank_members(user_id,department_id,joined_at) VALUES(?,?,?)", userID, departmentID, at.UTC()).Error
}

// Register creates the first administrator, an active employee (when the
// approval switch is off) or a pending application without account or tokens.
func (s *Store) Register(ctx context.Context, req types.RegisterRequest) (Outcome, error) {
	pw, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return Outcome{}, err
	}
	var out Outcome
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
			out = Outcome{Status: "first_admin"}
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
			requires, _, err := Rules(tx)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			if !requires {
				uid, err := s.createUser(ctx, tx, req.Username, req.Email, string(pw), false)
				if err != nil {
					return err
				}
				out = Outcome{Status: "active"}
				return AddMember(tx, uid, req.DepartmentID, now)
			}
			id := uuid.NewString()
			if err := tx.Exec("INSERT INTO bank_enrollments(id,username,email,department_id,status,password_hash,created_at) VALUES(?,?,?,?,'pending',?,?)", id, req.Username, req.Email, req.DepartmentID, string(pw), now).Error; err != nil {
				return err
			}
			approver, err := RegistrationApprover(tx, req.DepartmentID)
			if err != nil {
				return err
			}
			out = Outcome{Status: "pending", ApplicationID: id, Approver: &approver}
			return nil
		}
	})
	return out, err
}

func (s *Store) createUser(ctx context.Context, tx *gorm.DB, name, email, hash string, admin bool) (string, error) {
	if err := existingAccount(tx, name, email); err != nil {
		return "", err
	}
	if s.CreatePartition == nil {
		return "", errors.New("private partition unavailable")
	}
	tid, err := s.CreatePartition(ctx, tx, name+"的个人资料")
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

// Decide approves or rejects one pending application. authorize runs inside
// the same transaction with the application's department and must return an
// error when the actor may not decide it.
func (s *Store) Decide(ctx context.Context, actor, id string, approve bool, comment string, authorize func(tx *gorm.DB, departmentID string) error) error {
	return s.write(ctx, func(tx *gorm.DB) error {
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
		if authorize != nil {
			if err := authorize(tx, row.DepartmentID); err != nil {
				return err
			}
		}
		now := time.Now().UTC()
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
			if err := AddMember(tx, uid, row.DepartmentID, now); err != nil {
				return err
			}
			userID = &uid
			next = "approved"
		}
		var note *string
		if comment != "" {
			note = &comment
		}
		x := tx.Exec("UPDATE bank_enrollments SET status=?, password_hash='', user_id=?, decided_by=?, decided_at=?, comment=? WHERE id=? AND status='pending'", next, userID, actor, now, note, id)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return ErrApplication
		}
		return nil
	})
}

// Application returns the public status of one application; the identifier
// is an unguessable UUID handed only to the applicant.
func (s *Store) Application(ctx context.Context, id string) (*ApplicationStatus, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, gorm.ErrRecordNotFound
	}
	db := s.DB.WithContext(ctx)
	var row struct {
		ID             string
		Status         string
		Username       string
		DepartmentID   string
		DepartmentName string
		CreatedAt      time.Time
		DecidedAt      *time.Time
		Comment        *string
	}
	r := db.Table("bank_enrollments e").Joins("JOIN bank_departments d ON d.id=e.department_id").
		Select("e.id, e.status, e.username, e.department_id, d.name AS department_name, e.created_at, e.decided_at, e.comment").
		Where("e.id=?", id).Take(&row)
	if r.Error != nil {
		return nil, r.Error
	}
	approver, err := RegistrationApprover(db, row.DepartmentID)
	if err != nil {
		return nil, err
	}
	out := &ApplicationStatus{ID: row.ID, Status: row.Status, Username: row.Username, DepartmentName: row.DepartmentName,
		Approver: approver, CreatedAt: row.CreatedAt, DecidedAt: row.DecidedAt}
	if row.Comment != nil {
		out.Comment = *row.Comment
	}
	return out, nil
}
