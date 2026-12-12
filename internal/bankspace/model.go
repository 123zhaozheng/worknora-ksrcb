// Package bankspace implements the knowledge-space, sharing and approval model
// of docs/bank/space-sharing-contract.md. Native WeKnora knowledge bases stay
// where they are; this package only decides who may reach them and at which
// level, and feeds that decision into the native share hooks.
package bankspace

import (
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// Level is an access level of contract §1.2, ordered from low to high.
type Level string

const (
	LevelNone       Level = ""
	LevelSearchOnly Level = "search_only"
	LevelRead       Level = "read"
	LevelDownload   Level = "download"
	LevelEdit       Level = "edit"
	// LevelManage is never granted; it is the owner / department admin level.
	LevelManage Level = "manage"
)

var levelRank = map[Level]int{LevelSearchOnly: 1, LevelRead: 2, LevelDownload: 3, LevelEdit: 4, LevelManage: 5}

func (l Level) rank() int { return levelRank[l] }

// AtLeast reports whether l includes need. LevelNone includes nothing.
func (l Level) AtLeast(need Level) bool { return l.rank() > 0 && l.rank() >= need.rank() }

// Grantable reports whether l may be stored on a grant.
func (l Level) Grantable() bool { r := l.rank(); return r >= 1 && r <= 4 }

// OrgRole maps a level onto the native organization role (contract §4.1).
func (l Level) OrgRole() types.OrgMemberRole {
	switch {
	case l == LevelManage:
		return types.OrgRoleAdmin
	case l == LevelEdit:
		return types.OrgRoleEditor
	case l.rank() > 0:
		return types.OrgRoleViewer
	}
	return ""
}

func maxLevel(a, b Level) Level {
	if b.rank() > a.rank() {
		return b
	}
	return a
}

func minLevel(a, b Level) Level {
	if b.rank() < a.rank() {
		return b
	}
	return a
}

// Subject types of contract §1.3.
const (
	SubjectUser       = "user"
	SubjectGroup      = "group"
	SubjectDepartment = "department"
	SubjectPlaza      = "plaza"
	plazaSubjectID    = "*"
)

// Request kinds and statuses of contract §2.
const (
	KindRegistration    = "registration"
	KindDepartmentShare = "department_share"
	KindPlazaPublish    = "plaza_publish"

	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusWithdrawn = "withdrawn"

	ApproverDepartmentAdmin = "department_admin"
	ApproverSystemAdmin     = "system_admin"
)

// Settings is the singleton bank_settings row (contract §3.8).
type Settings struct {
	RegistrationRequiresApproval bool   `json:"registration_requires_approval"`
	ApproverRule                 string `json:"approver_rule"`
	EscalateAfterDays            int    `json:"escalate_after_days"`
	PlazaMaxLevel                Level  `json:"plaza_max_level"`
	PlazaWatermark               bool   `json:"plaza_watermark"`
	DepartmentDefaultLevel       Level  `json:"department_default_level"`
}

func defaultSettings() Settings {
	return Settings{RegistrationRequiresApproval: true, ApproverRule: "department_first", EscalateAfterDays: 3,
		PlazaMaxLevel: LevelRead, PlazaWatermark: true, DepartmentDefaultLevel: LevelRead}
}

func (s Settings) valid() bool {
	switch s.EscalateAfterDays {
	case 0, 1, 2, 3, 5, 7:
	default:
		return false
	}
	low := func(l Level) bool { return l.Grantable() && l != LevelEdit }
	return (s.ApproverRule == "department_first" || s.ApproverRule == "system_admin_only") &&
		low(s.PlazaMaxLevel) && low(s.DepartmentDefaultLevel)
}

// Access is one caller's effective access to one knowledge base.
type Access struct {
	Level     Level
	Watermark bool
	Reshare   bool
}

// Errors map onto the HTTP statuses of contract §3.
var (
	ErrForbidden   = errors.New("无权限执行此操作")
	ErrNotFound    = errors.New("对象不存在或已删除")
	ErrConflict    = errors.New("状态已变化，请刷新后重试")
	ErrInvalid     = errors.New("参数无效")
	ErrUnavailable = errors.New("服务暂时不可用，请稍后再试")
)

type detailed struct {
	kind error
	msg  string
}

func (e detailed) Error() string        { return e.msg }
func (e detailed) Is(target error) bool { return target == e.kind }

func forbidden(msg string) error { return detailed{ErrForbidden, msg} }
func invalid(msg string) error   { return detailed{ErrInvalid, msg} }
func conflict(msg string) error  { return detailed{ErrConflict, msg} }

// MessageSearchOnly is the contract §4.3 denial for original content.
const MessageSearchOnly = "仅检索权限，无法查看原文"

// MessageNoDownload denies the original file to a reader without download.
const MessageNoDownload = "当前权限不允许下载原文件"

// Dept is a department reference.
type Dept struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Person is a user reference.
type Person struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

// calendarDays counts natural days between two instants in the server zone.
func calendarDays(from, to time.Time) int {
	y1, m1, d1 := from.In(time.Local).Date()
	y2, m2, d2 := to.In(time.Local).Date()
	a := time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)
	b := time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}
