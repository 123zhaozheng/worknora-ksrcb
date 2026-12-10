package bankaccess

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// Reviewer is a colleague the current policy revision would let review a
// controlled library. It is a picker hint only: approval re-checks the
// reviewer's own live grant at the write boundary.
type Reviewer struct {
	UserID     string `json:"user_id"`
	Name       string `json:"name,omitempty"`
	EmployeeID string `json:"employee_id"`
}

// EligibleReviewers lists active members of the library's tenant who hold a
// current Review allowance on the library, excluding the caller. Only a
// caller who may author in the library can ask, so the list never widens
// what a reader can learn about the directory.
func (s *Service) EligibleReviewers(ctx context.Context, r Resource) ([]Reviewer, error) {
	if ctx == nil || r.TenantID == 0 || !validIdentifier(r.KBID) || !r.NativeAllowed {
		return nil, ErrInvalid
	}
	d, err := s.DecideActions(ctx, r, Author)
	if err != nil {
		return nil, err
	}
	if a := d[Author]; !a.Controlled || !a.Allowed {
		return nil, ErrDenied
	}
	caller, ok := ActorFromContext(ctx)
	if !ok {
		return nil, ErrDenied
	}
	st, err := s.state(ctx, r.TenantID)
	if err != nil || !st.valid {
		return nil, ErrUnavailable
	}
	q, err := s.connection(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(st.value.Members))
	for user, m := range st.value.Members {
		if m.Active && user != caller.UserID {
			ids = append(ids, user)
		}
	}
	out := []Reviewer{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		UserID   string
		Username string
		Role     types.TenantRole
	}
	err = q.Model(&types.TenantMember{}).
		Joins("JOIN users u ON u.id=tenant_members.user_id AND u.is_active=? AND u.deleted_at IS NULL", true).
		Where("tenant_members.tenant_id=? AND tenant_members.status=? AND tenant_members.user_id IN ?",
			r.TenantID, types.TenantMemberStatusActive, ids).
		Select("tenant_members.user_id, u.username, tenant_members.role").Find(&rows).Error
	if err != nil {
		return nil, ErrUnavailable
	}
	now := time.Now().UTC()
	for _, row := range rows {
		candidate := Actor{TenantID: r.TenantID, UserID: row.UserID, Role: row.Role}
		if reason, _ := evaluateAt(st.value, candidate, r, Review, now); reason != "allowed" {
			continue
		}
		name := row.Username
		if strings.Contains(name, "@") {
			name = "" // Email-style login identifiers are not display names.
		}
		out = append(out, Reviewer{UserID: row.UserID, Name: name, EmployeeID: st.value.Members[row.UserID].EmployeeID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EmployeeID < out[j].EmployeeID })
	return out, nil
}
