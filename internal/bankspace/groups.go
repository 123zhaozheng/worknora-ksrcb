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

type GroupSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	MemberCount int64     `json:"member_count"`
	MyRole      string    `json:"my_role"`
	OwnerName   string    `json:"owner_name"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type GroupMember struct {
	UserID         string `json:"user_id"`
	Name           string `json:"name"`
	DepartmentName string `json:"department_name,omitempty"`
	Role           string `json:"role"`
}

type GroupLibrary struct {
	KBID  string `json:"kb_id"`
	Name  string `json:"name"`
	Level Level  `json:"level"`
}

type GroupDetail struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Owner     Person         `json:"owner"`
	MyRole    string         `json:"my_role"`
	CreatedAt time.Time      `json:"created_at"`
	Members   []GroupMember  `json:"members"`
	Libraries []GroupLibrary `json:"libraries"`
}

type groupRow struct {
	ID          string
	OwnerUserID string
	Name        string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (groupRow) TableName() string { return "bank_user_groups" }

func groupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 40 {
		return "", invalid("用户组名称须为 1 至 40 个字符")
	}
	return name, nil
}

// groupRole returns owner / maintainer / member, or "" for outsiders.
func groupRole(db *gorm.DB, g groupRow, uid string) (string, error) {
	if g.OwnerUserID == uid {
		return "owner", nil
	}
	var role []string
	if err := db.Table("bank_user_group_members").Where("group_id=? AND user_id=?", g.ID, uid).Pluck("role", &role).Error; err != nil {
		return "", err
	}
	if len(role) == 0 {
		return "", nil
	}
	return role[0], nil
}

func loadGroup(db *gorm.DB, id string) (groupRow, error) {
	var g groupRow
	r := db.Where("id=?", id).Limit(1).Find(&g)
	if r.Error != nil {
		return g, r.Error
	}
	if r.RowsAffected != 1 {
		return g, ErrNotFound
	}
	return g, nil
}

func (s *Service) groupSummary(db *gorm.DB, g groupRow, uid string) (*GroupSummary, error) {
	role, err := groupRole(db, g, uid)
	if err != nil {
		return nil, err
	}
	n, err := groupMemberCount(db, g.ID)
	if err != nil {
		return nil, err
	}
	people, err := userNames(db, []string{g.OwnerUserID})
	if err != nil {
		return nil, err
	}
	return &GroupSummary{ID: g.ID, Name: g.Name, MemberCount: n, MyRole: role, OwnerName: people[g.OwnerUserID].Name, UpdatedAt: g.UpdatedAt}, nil
}

// Groups answers GET /groups: the groups I own or belong to.
func (s *Service) Groups(ctx context.Context, actor Actor) ([]GroupSummary, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := []GroupSummary{}
	if len(v.Groups) == 0 {
		return out, nil
	}
	var rows []groupRow
	if err := db.Where("id IN ?", v.Groups).Order("name, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, g := range rows {
		x, err := s.groupSummary(db, g, v.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, nil
}

// CreateGroup answers POST /groups.
func (s *Service) CreateGroup(ctx context.Context, actor Actor, name string) (*GroupSummary, error) {
	name, err := groupName(name)
	if err != nil {
		return nil, err
	}
	var out *GroupSummary
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := loadViewer(tx, actor.UserID); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&groupRow{}).Where("owner_user_id=? AND name=?", actor.UserID, name).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return conflict("已有同名用户组")
		}
		now := s.now().UTC()
		g := groupRow{ID: uuid.NewString(), OwnerUserID: actor.UserID, Name: name, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&g).Error; err != nil {
			return err
		}
		out, err = s.groupSummary(tx, g, actor.UserID)
		return err
	})
	return out, err
}

// groupWrite loads a group for a change that needs owner (or maintainer).
func groupWrite(tx *gorm.DB, actor Actor, id string, ownerOnly bool) (groupRow, string, error) {
	if _, err := loadViewer(tx, actor.UserID); err != nil {
		return groupRow{}, "", err
	}
	g, err := loadGroup(tx, id)
	if err != nil {
		return g, "", err
	}
	role, err := groupRole(tx, g, actor.UserID)
	if err != nil {
		return g, "", err
	}
	if role == "" {
		return g, "", ErrNotFound
	}
	if role != "owner" && (ownerOnly || role != "maintainer") {
		return g, role, forbidden("只有组主或维护者可以修改用户组")
	}
	return g, role, nil
}

func (s *Service) touchGroup(tx *gorm.DB, id string) error {
	return tx.Model(&groupRow{}).Where("id=?", id).Update("updated_at", s.now().UTC()).Error
}

// RenameGroup answers PATCH /groups/:id.
func (s *Service) RenameGroup(ctx context.Context, actor Actor, id, name string) (*GroupSummary, error) {
	name, err := groupName(name)
	if err != nil {
		return nil, err
	}
	var out *GroupSummary
	err = s.tx(ctx, func(tx *gorm.DB) error {
		g, _, err := groupWrite(tx, actor, id, false)
		if err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&groupRow{}).Where("owner_user_id=? AND name=? AND id<>?", g.OwnerUserID, name, g.ID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return conflict("已有同名用户组")
		}
		g.Name, g.UpdatedAt = name, s.now().UTC()
		if err := tx.Model(&groupRow{}).Where("id=?", g.ID).Updates(map[string]any{"name": name, "updated_at": g.UpdatedAt}).Error; err != nil {
			return err
		}
		out, err = s.groupSummary(tx, g, actor.UserID)
		return err
	})
	return out, err
}

// DeleteGroup answers DELETE /groups/:id (owner); its grants lapse with it.
func (s *Service) DeleteGroup(ctx context.Context, actor Actor, id string) error {
	return s.tx(ctx, func(tx *gorm.DB) error {
		g, _, err := groupWrite(tx, actor, id, true)
		if err != nil {
			return err
		}
		if err := tx.Where("subject_type=? AND subject_id=?", SubjectGroup, g.ID).Delete(&grantRow{}).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM bank_user_group_members WHERE group_id=?", g.ID).Error; err != nil {
			return err
		}
		return tx.Where("id=?", g.ID).Delete(&groupRow{}).Error
	})
}

// Group answers GET /groups/:id (members only).
func (s *Service) Group(ctx context.Context, actor Actor, id string) (*GroupDetail, error) {
	db, v, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	g, err := loadGroup(db, id)
	if err != nil {
		return nil, err
	}
	role, err := groupRole(db, g, v.ID)
	if err != nil {
		return nil, err
	}
	if role == "" {
		return nil, ErrNotFound
	}
	var members []struct {
		UserID string
		Role   string
	}
	if err := db.Table("bank_user_group_members").Where("group_id=?", g.ID).Select("user_id, role").Scan(&members).Error; err != nil {
		return nil, err
	}
	ids := []string{g.OwnerUserID}
	for _, m := range members {
		ids = append(ids, m.UserID)
	}
	people, err := userNames(db, ids)
	if err != nil {
		return nil, err
	}
	out := &GroupDetail{ID: g.ID, Name: g.Name, Owner: Person{UserID: g.OwnerUserID, Name: people[g.OwnerUserID].Name}, MyRole: role,
		CreatedAt: g.CreatedAt, Members: []GroupMember{}, Libraries: []GroupLibrary{}}
	for _, m := range members {
		p := people[m.UserID]
		out.Members = append(out.Members, GroupMember{UserID: m.UserID, Name: p.Name, DepartmentName: p.DepartmentName, Role: m.Role})
	}
	if err := db.Table("bank_kb_grants g").Joins("JOIN knowledge_bases b ON b.id=g.kb_id AND b.deleted_at IS NULL").
		Where("g.subject_type=? AND g.subject_id=?", SubjectGroup, g.ID).Select("g.kb_id AS kb_id, b.name AS name, g.level AS level").
		Order("b.name").Scan(&out.Libraries).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func memberRole(role string) (string, error) {
	if role == "" {
		role = "member"
	}
	if role != "maintainer" && role != "member" {
		return "", invalid("成员角色必须为 maintainer 或 member")
	}
	return role, nil
}

// AddGroupMember answers POST /groups/:id/members.
func (s *Service) AddGroupMember(ctx context.Context, actor Actor, id, user, role string) error {
	role, err := memberRole(role)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		g, _, err := groupWrite(tx, actor, id, false)
		if err != nil {
			return err
		}
		if user == g.OwnerUserID {
			return invalid("组主已在组内")
		}
		if _, err := loadViewer(tx, user); errors.Is(err, ErrForbidden) {
			return invalid("用户不存在或已停用")
		} else if err != nil {
			return err
		}
		var n int64
		if err := tx.Table("bank_user_group_members").Where("group_id=? AND user_id=?", g.ID, user).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			if err := tx.Exec("UPDATE bank_user_group_members SET role=? WHERE group_id=? AND user_id=?", role, g.ID, user).Error; err != nil {
				return err
			}
		} else if err := tx.Exec("INSERT INTO bank_user_group_members(group_id,user_id,role) VALUES(?,?,?)", g.ID, user, role).Error; err != nil {
			return err
		}
		return s.touchGroup(tx, g.ID)
	})
}

// SetGroupMemberRole answers PATCH /groups/:id/members/:user_id.
func (s *Service) SetGroupMemberRole(ctx context.Context, actor Actor, id, user, role string) error {
	role, err := memberRole(role)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		g, _, err := groupWrite(tx, actor, id, false)
		if err != nil {
			return err
		}
		x := tx.Exec("UPDATE bank_user_group_members SET role=? WHERE group_id=? AND user_id=?", role, g.ID, user)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return ErrNotFound
		}
		return s.touchGroup(tx, g.ID)
	})
}

// RemoveGroupMember answers DELETE /groups/:id/members/:user_id. Members may
// also leave a group themselves; the owner is never removable.
func (s *Service) RemoveGroupMember(ctx context.Context, actor Actor, id, user string) error {
	return s.tx(ctx, func(tx *gorm.DB) error {
		var g groupRow
		var err error
		if user == actor.UserID {
			if g, err = loadGroup(tx, id); err != nil {
				return err
			}
		} else if g, _, err = groupWrite(tx, actor, id, false); err != nil {
			return err
		}
		if user == g.OwnerUserID {
			return invalid("组主不能移出用户组")
		}
		x := tx.Exec("DELETE FROM bank_user_group_members WHERE group_id=? AND user_id=?", g.ID, user)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return ErrNotFound
		}
		return s.touchGroup(tx, g.ID)
	})
}
