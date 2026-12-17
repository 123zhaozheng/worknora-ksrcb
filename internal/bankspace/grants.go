package bankspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Subject struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
}

type Grant struct {
	ID            string    `json:"id"`
	Subject       Subject   `json:"subject"`
	Level         Level     `json:"level"`
	Watermark     bool      `json:"watermark"`
	Reshare       bool      `json:"reshare"`
	Category      string    `json:"category,omitempty"`
	CreatedByName string    `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

type AccessPolicy struct {
	PlazaMaxLevel  Level `json:"plaza_max_level"`
	PlazaWatermark bool  `json:"plaza_watermark"`
}

type LibraryAccess struct {
	KBID              string        `json:"kb_id"`
	Name              string        `json:"name"`
	Space             string        `json:"space"`
	MyLevel           Level         `json:"my_level"`
	CanManage         bool          `json:"can_manage"`
	CanReshare        bool          `json:"can_reshare"`
	Grants            []Grant       `json:"grants"`
	DepartmentRequest *ShareRequest `json:"department_request"`
	PlazaRequest      *ShareRequest `json:"plaza_request"`
	Policy            AccessPolicy  `json:"policy"`
}

type GrantInput struct {
	SubjectType string `json:"subject_type"`
	SubjectID   string `json:"subject_id"`
	Level       Level  `json:"level"`
	Watermark   bool   `json:"watermark"`
	Reshare     bool   `json:"reshare"`
}

type GrantPatch struct {
	Level     *Level `json:"level"`
	Watermark *bool  `json:"watermark"`
	Reshare   *bool  `json:"reshare"`
}

func userNames(db *gorm.DB, ids []string) (map[string]Owner, error) {
	return lookupUserNames(db, ids, false)
}

// A group roster shows only active affiliations. Existing grant and approval
// views can still resolve a historical user's department.
func lookupUserNames(db *gorm.DB, ids []string, liveDepartmentsOnly bool) (map[string]Owner, error) {
	out := map[string]Owner{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID             string
		Username       string
		DepartmentName *string
	}
	departments := "LEFT JOIN bank_departments d ON d.id=m.department_id"
	if liveDepartmentsOnly {
		departments += " AND d.enabled AND u.is_active AND u.deleted_at IS NULL"
	}
	if err := db.Table("users u").Joins("LEFT JOIN bank_members m ON m.user_id=u.id").Joins(departments).
		Where("u.id IN ?", ids).Select("u.id, u.username, d.name AS department_name").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		o := Owner{UserID: r.ID, Name: r.Username}
		if r.DepartmentName != nil {
			o.DepartmentName = *r.DepartmentName
		}
		out[r.ID] = o
	}
	return out, nil
}

func departmentMemberCount(db *gorm.DB, id string) (int64, error) {
	var n int64
	err := db.Table("bank_members m").Joins("JOIN users u ON u.id=m.user_id").
		Where("m.department_id=? AND u.is_active=? AND u.deleted_at IS NULL", id, true).Count(&n).Error
	return n, err
}

func groupMemberCount(db *gorm.DB, id string) (int64, error) {
	var n int64
	err := db.Table("bank_user_group_members").Where("group_id=?", id).Count(&n).Error
	return n + 1, err // the owner is always in the group
}

// grantViews resolves subject and creator names.
func grantViews(db *gorm.DB, rows []grantRow) ([]Grant, error) {
	ids := []string{}
	for _, g := range rows {
		ids = append(ids, g.CreatedBy)
		if g.SubjectType == SubjectUser {
			ids = append(ids, g.SubjectID)
		}
	}
	people, err := userNames(db, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Grant, 0, len(rows))
	for _, g := range rows {
		sub := Subject{Type: g.SubjectType, ID: g.SubjectID}
		switch g.SubjectType {
		case SubjectUser:
			p := people[g.SubjectID]
			sub.Name, sub.Detail = p.Name, p.DepartmentName
		case SubjectGroup:
			var name string
			_ = db.Table("bank_user_groups").Select("name").Where("id=?", g.SubjectID).Row().Scan(&name)
			n, err := groupMemberCount(db, g.SubjectID)
			if err != nil {
				return nil, err
			}
			sub.Name, sub.Detail = name, fmt.Sprintf("%d 人", n)
		case SubjectDepartment:
			var name string
			_ = db.Table("bank_departments").Select("name").Where("id=?", g.SubjectID).Row().Scan(&name)
			n, err := departmentMemberCount(db, g.SubjectID)
			if err != nil {
				return nil, err
			}
			sub.Name, sub.Detail = name, fmt.Sprintf("%d 人", n)
		case SubjectPlaza:
			sub.Name = "共享知识广场"
		}
		x := Grant{ID: g.ID, Subject: sub, Level: g.Level, Watermark: g.Watermark, Reshare: g.Reshare,
			CreatedByName: people[g.CreatedBy].Name, CreatedAt: g.CreatedAt}
		if g.Category != nil {
			x.Category = *g.Category
		}
		out = append(out, x)
	}
	return out, nil
}

// LibraryAccess answers GET /libraries/:kb_id/access. Grants are listed to
// managers and reshare holders only; other readers see the library state.
func (s *Service) LibraryAccess(ctx context.Context, actor Actor, kbID string) (*LibraryAccess, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	kb, d, a, err := s.libraryFor(db, v, kbID)
	if err != nil {
		return nil, err
	}
	if a.Level == LevelNone {
		return nil, ErrForbidden
	}
	out := &LibraryAccess{KBID: kb.ID, Name: kb.Name, Space: d.naturalSpace(kb), MyLevel: a.Level,
		CanManage: a.Level == LevelManage, CanReshare: a.Level == LevelManage || a.Reshare, Grants: []Grant{},
		Policy: AccessPolicy{PlazaMaxLevel: d.settings.PlazaMaxLevel, PlazaWatermark: d.settings.PlazaWatermark}}
	if out.CanReshare {
		var rows []grantRow
		if err := db.Where("kb_id=?", kb.ID).Order("created_at, id").Find(&rows).Error; err != nil {
			return nil, err
		}
		if out.Grants, err = grantViews(db, rows); err != nil {
			return nil, err
		}
	}
	for _, kind := range []string{KindDepartmentShare, KindPlazaPublish} {
		if kind == KindPlazaPublish && !out.CanManage {
			continue
		}
		var row requestRow
		r := db.Where("kb_id=? AND kind=?", kb.ID, kind).Order("created_at DESC, id DESC").Limit(1).Find(&row)
		if r.Error != nil {
			return nil, r.Error
		}
		if r.RowsAffected == 0 {
			continue
		}
		view, err := s.shareRequestView(db, d.settings, row)
		if err != nil {
			return nil, err
		}
		if kind == KindDepartmentShare {
			out.DepartmentRequest = view
		} else {
			out.PlazaRequest = view
		}
	}
	return out, nil
}

// writeAccess re-reads the caller's live access inside a transaction.
func writeAccess(tx *gorm.DB, actor Actor, kbID string) (*viewer, kbRow, *decision, Access, error) {
	v, err := loadViewer(tx, actor.UserID)
	if err != nil {
		return nil, kbRow{}, nil, Access{}, err
	}
	if v.TenantID != actor.TenantID {
		return nil, kbRow{}, nil, Access{}, ErrForbidden
	}
	kb, err := loadKB(tx, kbID)
	if err != nil {
		return nil, kbRow{}, nil, Access{}, err
	}
	d, err := newDecision(tx, v, []string{kb.ID})
	if err != nil {
		return nil, kbRow{}, nil, Access{}, err
	}
	return v, kb, d, d.access(kb), nil
}

// isOwnerSubject reports whether a user subject already manages the library.
func isOwnerSubject(tx *gorm.DB, kb kbRow, userID string) (bool, error) {
	v, err := loadViewer(tx, userID)
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	d, err := newDecision(tx, v, []string{kb.ID})
	if err != nil {
		return false, err
	}
	return d.owns(kb), nil
}

// AddGrant answers POST /libraries/:kb_id/grants (direct, no approval). Only
// managers and reshare holders may call it, never above their own level.
func (s *Service) AddGrant(ctx context.Context, actor Actor, kbID string, in GrantInput) (*Grant, error) {
	if in.SubjectType != SubjectUser && in.SubjectType != SubjectGroup {
		return nil, invalid("只能直接授权给用户或用户组；部门与广场请提交申请")
	}
	if !in.Level.Grantable() {
		return nil, invalid("无效的权限级别")
	}
	var out []Grant
	err := s.tx(ctx, func(tx *gorm.DB) error {
		_, kb, _, mine, err := writeAccess(tx, actor, kbID)
		if err != nil {
			return err
		}
		if err := mayReshare(mine, in.Level); err != nil {
			return err
		}
		if mine.Level != LevelManage && mine.Watermark {
			in.Watermark = true // resharing never removes a watermark
		}
		switch in.SubjectType {
		case SubjectUser:
			if in.SubjectID == actor.UserID {
				return invalid("不能授权给自己")
			}
			var n int64
			if err := tx.Table("users").Where("id=? AND is_active=? AND deleted_at IS NULL", in.SubjectID, true).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return invalid("用户不存在或已停用")
			}
			owner, err := isOwnerSubject(tx, kb, in.SubjectID)
			if err != nil {
				return err
			}
			if owner {
				return invalid("该用户已是此知识库的管理者")
			}
		case SubjectGroup:
			var n int64
			if err := tx.Table("bank_user_groups").Where("id=?", in.SubjectID).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return invalid("用户组不存在")
			}
		}
		var existing grantRow
		r := tx.Where("kb_id=? AND subject_type=? AND subject_id=?", kb.ID, in.SubjectType, in.SubjectID).Limit(1).Find(&existing)
		if r.Error != nil {
			return r.Error
		}
		now := s.now().UTC()
		if r.RowsAffected == 1 {
			if mine.Level != LevelManage && existing.Level.rank() > mine.Level.rank() {
				return forbidden("不能修改高于自己权限的授权")
			}
			existing.Level, existing.Watermark, existing.Reshare = in.Level, in.Watermark, in.Reshare
			if err := tx.Model(&grantRow{}).Where("id=?", existing.ID).
				Updates(map[string]any{"level": in.Level, "watermark": in.Watermark, "reshare": in.Reshare}).Error; err != nil {
				return err
			}
		} else {
			existing = grantRow{ID: uuid.NewString(), KBID: kb.ID, OwnerTenantID: kb.TenantID, SubjectType: in.SubjectType,
				SubjectID: in.SubjectID, Level: in.Level, Watermark: in.Watermark, Reshare: in.Reshare, CreatedBy: actor.UserID, CreatedAt: now}
			if err := tx.Create(&existing).Error; err != nil {
				return err
			}
		}
		out, err = grantViews(tx, []grantRow{existing})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func mayReshare(mine Access, level Level) error {
	if mine.Level == LevelManage {
		return nil
	}
	if !mine.Reshare {
		return forbidden("只有库主人或可再授权的成员可以修改共享设置")
	}
	if level.rank() > mine.Level.rank() {
		return forbidden("再授权的级别不能高于自己的级别")
	}
	return nil
}

// approvedCap is the highest level a department / plaza grant may be raised
// back to: the level its latest approval decided (contract §3.4 PATCH).
func approvedCap(tx *gorm.DB, settings Settings, g grantRow) (Level, error) {
	kind := KindDepartmentShare
	if g.SubjectType == SubjectPlaza {
		kind = KindPlazaPublish
	}
	q := tx.Model(&requestRow{}).Where("kb_id=? AND kind=? AND status=?", g.KBID, kind, StatusApproved)
	if kind == KindDepartmentShare {
		q = q.Where("department_id=?", g.SubjectID)
	}
	var row requestRow
	r := q.Order("decided_at DESC, id DESC").Limit(1).Find(&row)
	if r.Error != nil {
		return LevelNone, r.Error
	}
	limit := LevelEdit // automatic department grant of a department library
	if r.RowsAffected == 1 {
		limit = row.Level
		if row.DecidedLevel != nil && Level(*row.DecidedLevel).Grantable() {
			limit = Level(*row.DecidedLevel)
		}
	} else if kind == KindPlazaPublish {
		limit = g.Level
	}
	if kind == KindPlazaPublish {
		limit = minLevel(limit, settings.PlazaMaxLevel)
	}
	return limit, nil
}

// UpdateGrant answers PATCH /libraries/:kb_id/grants/:grant_id.
func (s *Service) UpdateGrant(ctx context.Context, actor Actor, kbID, grantID string, p GrantPatch) (*Grant, error) {
	var out []Grant
	err := s.tx(ctx, func(tx *gorm.DB) error {
		_, kb, d, mine, err := writeAccess(tx, actor, kbID)
		if err != nil {
			return err
		}
		var g grantRow
		r := tx.Where("id=? AND kb_id=?", grantID, kb.ID).Limit(1).Find(&g)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrNotFound
		}
		level := g.Level
		if p.Level != nil {
			level = *p.Level
		}
		if !level.Grantable() {
			return invalid("无效的权限级别")
		}
		watermark, reshare := g.Watermark, g.Reshare
		if p.Watermark != nil {
			watermark = *p.Watermark
		}
		if p.Reshare != nil {
			reshare = *p.Reshare
		}
		switch g.SubjectType {
		case SubjectUser, SubjectGroup:
			if err := mayReshare(mine, maxLevel(level, g.Level)); err != nil {
				return err
			}
			if mine.Level != LevelManage && mine.Watermark {
				watermark = true
			}
		default:
			if mine.Level != LevelManage {
				return forbidden("只有库主人可以调整部门共享与广场发布")
			}
			limit, err := approvedCap(tx, d.settings, g)
			if err != nil {
				return err
			}
			if level.rank() > limit.rank() {
				return invalid("不能高于审批通过的级别")
			}
			if g.SubjectType == SubjectPlaza && d.settings.PlazaWatermark {
				watermark = true
			}
		}
		if err := tx.Model(&grantRow{}).Where("id=?", g.ID).
			Updates(map[string]any{"level": level, "watermark": watermark, "reshare": reshare}).Error; err != nil {
			return err
		}
		g.Level, g.Watermark, g.Reshare = level, watermark, reshare
		out, err = grantViews(tx, []grantRow{g})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// DeleteGrant answers DELETE /libraries/:kb_id/grants/:grant_id; it also
// withdraws a department share or unpublishes from the plaza.
func (s *Service) DeleteGrant(ctx context.Context, actor Actor, kbID, grantID string) error {
	return s.tx(ctx, func(tx *gorm.DB) error {
		_, kb, _, mine, err := writeAccess(tx, actor, kbID)
		if err != nil {
			return err
		}
		var g grantRow
		r := tx.Where("id=? AND kb_id=?", grantID, kb.ID).Limit(1).Find(&g)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrNotFound
		}
		if mine.Level != LevelManage {
			if g.SubjectType != SubjectUser && g.SubjectType != SubjectGroup {
				return forbidden("只有库主人可以取消部门共享或下架广场")
			}
			if !mine.Reshare || g.CreatedBy != actor.UserID {
				return forbidden("只能撤销自己授予的权限")
			}
		}
		return tx.Where("id=?", g.ID).Delete(&grantRow{}).Error
	})
}

type requestRow struct {
	PlazaGrantID    *string `gorm:"column:plaza_grant_id"`
	ID              string
	Kind            string
	Status          string
	KBID            string `gorm:"column:kb_id"`
	ApplicantUserID string
	DepartmentID    *string
	Level           Level
	Watermark       bool
	Reshare         bool
	Category        *string
	Note            *string
	DecidedLevel    *string
	Comment         *string
	CreatedAt       time.Time
	DecidedAt       *time.Time
	DecidedBy       *string
}

func (requestRow) TableName() string { return "bank_share_requests" }

type ShareRequestInput struct {
	Documents    []PlazaDocument `json:"documents"`
	Target       string          `json:"target"`
	DepartmentID string          `json:"department_id"`
	Level        Level           `json:"level"`
	Watermark    bool            `json:"watermark"`
	Reshare      bool            `json:"reshare"`
	Category     string          `json:"category"`
	Note         string          `json:"note"`
}

func optional(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// RequestShare answers POST /libraries/:kb_id/share-requests. Only the
// library manager may apply; reshare holders cannot (contract §1.2).
func (s *Service) RequestShare(ctx context.Context, actor Actor, kbID string, in ShareRequestInput) (*ShareRequest, error) {
	if !in.Level.Grantable() {
		return nil, invalid("无效的权限级别")
	}
	if utf8.RuneCountInString(in.Category) > 40 || utf8.RuneCountInString(in.Note) > 500 {
		return nil, invalid("分类不超过 40 字，说明不超过 500 字")
	}
	var row requestRow
	var settings Settings
	err := s.tx(ctx, func(tx *gorm.DB) error {
		v, kb, d, mine, err := writeAccess(tx, actor, kbID)
		if err != nil {
			return err
		}
		if mine.Level != LevelManage {
			return forbidden("只有库主人可以申请部门共享或广场发布")
		}
		settings = d.settings
		row = requestRow{ID: uuid.NewString(), Status: StatusPending, KBID: kb.ID, ApplicantUserID: v.ID, Level: in.Level,
			Watermark: in.Watermark, Reshare: in.Reshare, Category: optional(in.Category), Note: optional(in.Note), CreatedAt: s.now().UTC()}
		switch in.Target {
		case SpaceDepartment:
			row.Kind = KindDepartmentShare
			dept := in.DepartmentID
			if dept == "" && v.Dept != nil {
				dept = v.Dept.ID
			}
			target, err := loadDepartment(tx, dept)
			if errors.Is(err, ErrNotFound) {
				return invalid("请选择目标部门")
			}
			if err != nil {
				return err
			}
			if !target.Enabled {
				return invalid("目标部门已停用")
			}
			if target.TenantID != nil && *target.TenantID == kb.TenantID {
				return invalid("该知识库已在此部门空间中")
			}
			row.DepartmentID = &target.ID
			row.Category = nil
		case SpacePlaza:
			row.Kind = KindPlazaPublish
			// A reshare grant operates on a whole library, not a batch.
			row.Reshare = false
			for _, grant := range d.grants[kbID] {
				if grant.SubjectType == SubjectPlaza {
					row.Level, row.Watermark = d.effectiveGrant(grant)
					row.Category = grant.Category
					row.PlazaGrantID = &grant.ID
				}
			}
			if row.Level.rank() > settings.PlazaMaxLevel.rank() {
				return invalid("广场发布级别不能高于管理员设置的上限")
			}
			if settings.PlazaWatermark {
				row.Watermark = true
			}
		default:
			return invalid("target 必须为 department 或 plaza")
		}
		var n int64
		if err := tx.Model(&requestRow{}).Where("kb_id=? AND kind=? AND status=?", kb.ID, row.Kind, StatusPending).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return conflict("该知识库已有待审批的同类申请")
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if row.Kind == KindPlazaPublish {
			return s.checkPlazaBatch(tx, kb, in.Documents, row.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.shareRequestView(s.db.WithContext(ctx), settings, row)
}

// Withdraw answers POST /share-requests/:id/withdraw (applicant, pending only).
func (s *Service) Withdraw(ctx context.Context, actor Actor, id string) (*ShareRequest, error) {
	var row requestRow
	err := s.tx(ctx, func(tx *gorm.DB) error {
		r := tx.Where("id=?", id).Limit(1).Find(&row)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrNotFound
		}
		if row.ApplicantUserID != actor.UserID {
			return forbidden("只能撤回自己的申请")
		}
		now := s.now().UTC()
		x := tx.Model(&requestRow{}).Where("id=? AND status=?", id, StatusPending).
			Updates(map[string]any{"status": StatusWithdrawn, "decided_at": now, "decided_by": actor.UserID})
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return conflict("申请已处理，无法撤回")
		}
		row.Status, row.DecidedAt, row.DecidedBy = StatusWithdrawn, &now, &actor.UserID
		return nil
	})
	if err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	settings, err := loadSettings(db)
	if err != nil {
		return nil, err
	}
	return s.shareRequestView(db, settings, row)
}
