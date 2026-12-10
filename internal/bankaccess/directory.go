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

var (
	errDirectoryDuplicate = errors.New("directory: duplicate name")
	errDirectoryNonempty  = errors.New("directory: in use")
)

type DirectoryUnit struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	OrganizationID string `json:"organization_id,omitempty"`
}
type DirectoryPerson struct {
	UserID     string           `json:"user_id"`
	Name       string           `json:"name"`
	NativeRole types.TenantRole `json:"native_role"`
}
type DirectoryMember struct {
	DirectoryPerson
	DepartmentID      string `json:"department_id"`
	Active            bool   `json:"active"`
	DepartmentManager bool   `json:"department_manager"`
	CanCreateLibrary  bool   `json:"can_create_library"`
	Protected         bool   `json:"protected"`
}
type DirectorySnapshot struct {
	Revision      int64             `json:"revision"`
	Organizations []DirectoryUnit   `json:"organizations"`
	Departments   []DirectoryUnit   `json:"departments"`
	Members       []DirectoryMember `json:"members"`
}

func directoryAdmin(a Actor, m Member) bool {
	return m.Active && m.DirectoryAdmin && a.Role.HasPermission(types.TenantRoleAdmin)
}
func validDirectoryName(v string) bool {
	return v != "" && v == strings.TrimSpace(v) && len(v) <= 320 && utf8.ValidString(v) && utf8.RuneCountInString(v) <= 80 &&
		!strings.ContainsAny(v, "<>&") && strings.IndexFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}
func validDirectorySchema(p Policy) bool {
	if len(p.Organizations) > 1000 || len(p.DepartmentOrganizations) > 4000 {
		return false
	}
	for id, name := range p.Organizations {
		if !validIdentifier(id) || !validDirectoryName(name) {
			return false
		}
	}
	for dep, org := range p.DepartmentOrganizations {
		if p.DepartmentLabels[dep] == "" || p.Organizations[org] == "" {
			return false
		}
	}
	return true
}
func (s *Service) directoryActor(ctx context.Context) (Actor, policyState, error) {
	a, st, e := s.localSession(ctx)
	if e != nil {
		return a, st, e
	}
	if !st.valid || !directoryAdmin(a, st.value.Members[a.UserID]) {
		return a, st, ErrDenied
	}
	return a, st, nil
}
func peopleQuery(db *gorm.DB, tenant uint64) *gorm.DB {
	return db.Table("tenant_members AS tm").Joins("JOIN users AS u ON u.id=tm.user_id AND u.deleted_at IS NULL").
		Where("tm.tenant_id=? AND tm.deleted_at IS NULL", tenant)
}
func (s *Service) directoryStillCurrent(ctx context.Context, a Actor, rev int64) error {
	now, st, e := s.directoryActor(ctx)
	if e != nil {
		return e
	}
	if a != now || rev != st.revision {
		return ErrConflict
	}
	return nil
}
func (s *Service) Directory(ctx context.Context) (DirectorySnapshot, error) {
	a, st, e := s.directoryActor(ctx)
	if e != nil {
		return DirectorySnapshot{}, e
	}
	out := DirectorySnapshot{Revision: st.revision, Organizations: []DirectoryUnit{}, Departments: []DirectoryUnit{}, Members: []DirectoryMember{}}
	p := st.value
	for id, name := range p.Organizations {
		out.Organizations = append(out.Organizations, DirectoryUnit{ID: id, Name: name})
	}
	depts := map[string]string{}
	for id, name := range p.DepartmentLabels {
		depts[id] = name
	}
	// Backward-compatible with older records which only had a department code.
	for _, m := range p.Members {
		if _, ok := depts[m.Department]; m.Department != "" && !ok {
			depts[m.Department] = ""
		}
	}
	for _, kb := range p.Libraries {
		if _, ok := depts[kb.Department]; !ok {
			depts[kb.Department] = ""
		}
	}
	for id, name := range depts {
		out.Departments = append(out.Departments, DirectoryUnit{ID: id, Name: name, OrganizationID: p.DepartmentOrganizations[id]})
	}
	order := func(units []DirectoryUnit) {
		sort.Slice(units, func(i, j int) bool {
			a, b := units[i], units[j]
			if a.OrganizationID != b.OrganizationID {
				return a.OrganizationID < b.OrganizationID
			}
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return a.ID < b.ID
		})
	}
	order(out.Organizations)
	order(out.Departments)
	ids := make([]string, 0, len(p.Members))
	for id := range p.Members {
		ids = append(ids, id)
	}
	// Batches stay within SQLite's host-parameter upper bound on every build.
	for i := 0; i < len(ids); i += 200 {
		var rows []struct {
			UserID, Name string
			NativeRole   types.TenantRole
			Enabled      bool
		}
		q := peopleQuery(s.db.WithContext(ctx), a.TenantID).Select("tm.user_id AS user_id, u.username AS name, tm.role AS native_role, (tm.status=? AND u.is_active=?) AS enabled", types.TenantMemberStatusActive, true).
			Where("tm.user_id IN ?", ids[i:min(i+200, len(ids))]).Scan(&rows)
		if q.Error != nil {
			return DirectorySnapshot{}, ErrUnavailable
		}
		for _, r := range rows {
			m := p.Members[r.UserID]
			out.Members = append(out.Members, DirectoryMember{
				DirectoryPerson: DirectoryPerson{r.UserID, r.Name, r.NativeRole}, DepartmentID: m.Department, Active: m.Active && r.Enabled,
				DepartmentManager: m.DepartmentManager, CanCreateLibrary: m.CanCreateLibrary, Protected: r.UserID == a.UserID || m.PolicyAdmin || m.DirectoryAdmin || !r.Enabled || r.NativeRole.HasPermission(types.TenantRoleAdmin)})
		}
	}
	sort.Slice(out.Members, func(i, j int) bool {
		a, b := out.Members[i], out.Members[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.UserID < b.UserID
	})
	if e = s.directoryStillCurrent(ctx, a, st.revision); e != nil {
		return DirectorySnapshot{}, e
	}
	return out, nil
}
func (s *Service) DirectoryCandidates(ctx context.Context, query string) ([]DirectoryPerson, error) {
	a, st, e := s.directoryActor(ctx)
	if e != nil {
		return nil, e
	}
	term := strings.TrimSpace(query)
	if !validDirectoryName(term) || utf8.RuneCountInString(term) > 50 {
		return nil, ErrInvalid
	}
	term = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(term))
	out := []DirectoryPerson{}
	e = peopleQuery(s.db.WithContext(ctx), a.TenantID).Select("tm.user_id AS user_id, u.username AS name, tm.role AS native_role").
		Where("tm.status=? AND u.is_active=? AND tm.role IN (?,?) AND LOWER(u.username) LIKE ? ESCAPE '!'", types.TenantMemberStatusActive, true, types.TenantRoleViewer, types.TenantRoleContributor, "%"+term+"%").
		Order("u.username,tm.user_id").Limit(30).Scan(&out).Error
	if e != nil {
		return nil, ErrUnavailable
	}
	safe := out[:0]
	for _, person := range out {
		m := st.value.Members[person.UserID]
		if person.UserID != a.UserID && !m.PolicyAdmin && !m.DirectoryAdmin {
			safe = append(safe, person)
		}
	}
	if e = s.directoryStillCurrent(ctx, a, st.revision); e != nil {
		return nil, e
	}
	return safe, nil
}

type directoryChange struct {
	Revision int64  `json:"revision"`
	ID       string `json:"id"`
}
type directoryEdit func(*Policy, *gorm.DB, Actor) (string, error)

// The directory, scoped assignments and effective permissions share one CAS
// revision. No window exists between changing department and revoking old
// rights. Sensitive text and search strings are never copied to audit.
func (s *Service) mutateDirectory(ctx context.Context, rev int64, action string, f directoryEdit) (directoryChange, error) {
	a, st, e := s.directoryActor(ctx)
	if e != nil {
		return directoryChange{}, e
	}
	if rev != st.revision {
		return directoryChange{}, ErrConflict
	}
	if rev <= 0 || rev == math.MaxInt64 {
		return directoryChange{}, ErrInvalid
	}
	result := directoryChange{Revision: rev + 1}
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Acquire the write lock before checking effective actor/target roles.
		var row policyRow
		q := tx.Table("bank_access_policies").Select("revision", "policy_json").Where("tenant_id=?", a.TenantID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row)
		if q.Error != nil {
			return ErrUnavailable
		}
		if row.Revision != rev {
			return ErrConflict
		}
		p, err := decodePolicy(row.PolicyJSON)
		if err != nil {
			return ErrUnavailable
		}
		// Actor membership is locked independently of the protected policy.
		var tm types.TenantMember
		err = tx.Model(&types.TenantMember{}).Select("role").Where("tenant_id=? AND user_id=? AND status=?", a.TenantID, a.UserID, types.TenantMemberStatusActive).Clauses(clause.Locking{Strength: "SHARE"}).Take(&tm).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if err != nil {
			return ErrUnavailable
		}
		if !directoryAdmin(a, p.Members[a.UserID]) || !tm.Role.HasPermission(types.TenantRoleAdmin) {
			return ErrDenied
		}
		// Capture membership state by value for a human-meaningful audit verb.
		prior := make(map[string]Member)
		if action == "directory_member_update" {
			for id, m := range p.Members {
				prior[id] = m
			}
		}
		target, err := f(&p, tx, a)
		if err != nil {
			return err
		}
		if !validPolicy(p) {
			return ErrInvalid
		}
		raw, err := json.Marshal(p)
		if err != nil || len(raw) > MaxPolicyBytes {
			return ErrInvalid
		}
		q = tx.Table("bank_access_policies").Where("tenant_id=? AND revision=?", a.TenantID, rev).Updates(map[string]any{"policy_json": string(raw), "revision": rev + 1})
		if q.Error != nil {
			return ErrUnavailable
		}
		if q.RowsAffected != 1 {
			return ErrConflict
		}
		result.ID = target
		event := Event{ID: uuid.NewString(), TenantID: a.TenantID, ActorID: a.UserID, Action: action, Outcome: "allowed", Reason: "directory", PolicyRevision: rev + 1, OccurredAt: time.Now().UTC()}
		change := directoryTarget(event, target, prior, p)
		if tx.Create(&event).Error != nil || tx.Create(&change).Error != nil {
			return ErrUnavailable
		}
		return nil
	})
	if e != nil {
		return directoryChange{}, e
	}
	return result, nil
}
