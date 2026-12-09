package bankaccess

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Capabilities struct {
	TenantID       uint64 `json:"tenant_id"`
	PolicyRevision int64  `json:"policy_revision"`
	Employee       bool   `json:"employee"`
	Administrator  bool   `json:"administrator"`
}

type Workspace struct {
	KBID      string `json:"kb_id"`
	Name      string `json:"name"`
	CanRead   bool   `json:"can_read"`
	CanAuthor bool   `json:"can_author"`
	CanReview bool   `json:"can_review"`
}

type EditablePolicy struct {
	Revision  int64                    `json:"revision"`
	Space     Scope                    `json:"space"`
	Libraries map[string]LibraryPolicy `json:"libraries"`
}

func permittedAdmin(actor Actor, m Member) bool {
	return m.Active && m.PolicyAdmin && actor.Role.HasPermission(types.TenantRoleAdmin)
}

func (s *Service) localSession(ctx context.Context) (Actor, policyState, error) {
	a, ok := ActorFromContext(ctx)
	if !ok {
		return Actor{}, policyState{}, ErrDenied
	}
	st, err := s.state(ctx, a.TenantID)
	if err != nil {
		return Actor{}, policyState{}, err
	}
	if !st.valid {
		if st.revision > 0 {
			return Actor{}, policyState{}, ErrUnavailable
		}
		return Actor{TenantID: a.TenantID}, st, nil
	}
	a, active, err := s.liveActor(ctx, a)
	if err != nil {
		return Actor{}, policyState{}, err
	}
	if !active {
		return Actor{}, policyState{}, ErrDenied
	}
	return a, st, nil
}

func (s *Service) WhoAmI(ctx context.Context) (Capabilities, error) {
	a, st, err := s.localSession(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	out := Capabilities{TenantID: a.TenantID}
	m, exists := st.value.Members[a.UserID]
	if exists && m.Active {
		out.Employee, out.PolicyRevision = true, st.revision
		out.Administrator = permittedAdmin(a, m)
	}
	return out, nil
}

func (s *Service) Workspaces(ctx context.Context) ([]Workspace, error) {
	a, st, err := s.localSession(ctx)
	if err != nil {
		return nil, err
	}
	out := []Workspace{}
	if !st.valid || a.UserID == "" {
		return out, nil
	}
	wanted := make(map[string]Workspace)
	ids := make([]string, 0)
	for kb := range st.markers {
		// All scoped results here are from the authenticated native workspace.
		// Its active viewer can read metadata for native same-workspace KBs;
		// Author and Review additionally impose their own native contributor floor.
		r := Resource{TenantID: a.TenantID, KBID: kb, NativeAllowed: true}
		w := Workspace{KBID: kb, CanRead: decideState(st, a, true, r, Catalog).Allowed,
			CanAuthor: decideState(st, a, true, r, Author).Allowed, CanReview: decideState(st, a, true, r, Review).Allowed}
		if w.CanRead || w.CanAuthor || w.CanReview {
			wanted[kb], ids = w, append(ids, kb)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var native []struct{ ID, Name string }
	if s.db.WithContext(ctx).Model(&types.KnowledgeBase{}).Select("id", "name").
		Where("tenant_id=? AND id IN ?", a.TenantID, ids).Order("id").Find(&native).Error != nil {
		return nil, ErrUnavailable
	}
	for _, n := range native {
		item := wanted[n.ID]
		item.Name = n.Name
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) administrator(ctx context.Context) (Actor, policyState, error) {
	a, st, e := s.localSession(ctx)
	if e != nil {
		return a, st, e
	}
	if !st.valid || !permittedAdmin(a, st.value.Members[a.UserID]) {
		return a, st, ErrDenied
	}
	return a, st, nil
}

func (s *Service) GetPolicy(ctx context.Context) (EditablePolicy, error) {
	_, st, e := s.administrator(ctx)
	if e != nil {
		return EditablePolicy{}, e
	}
	return EditablePolicy{Revision: st.revision, Space: st.value.Space, Libraries: st.value.Libraries}, nil
}

func (s *Service) UpdatePolicy(ctx context.Context, input EditablePolicy) (int64, error) {
	a, st, e := s.administrator(ctx)
	if e != nil {
		return 0, e
	}
	if input.Revision != st.revision {
		return 0, ErrConflict
	}
	if st.revision == math.MaxInt64 || input.Libraries == nil || len(input.Libraries) != len(st.value.Libraries) {
		return 0, ErrInvalid
	}
	for id, current := range st.value.Libraries {
		if next, ok := input.Libraries[id]; !ok || !st.markers[id] || next.Department != current.Department {
			return 0, ErrInvalid
		}
	}
	// Identity, active membership, clearance and provisioned owning
	// department are not editable by a Web policy administrator.
	payload := Policy{Members: st.value.Members, Space: input.Space, Libraries: input.Libraries}
	if !validPolicy(payload) {
		return 0, ErrInvalid
	}
	raw, e := json.Marshal(payload)
	if e != nil || len(raw) > MaxPolicyBytes {
		return 0, ErrInvalid
	}
	next := st.revision + 1
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Table("bank_access_policies").Where("tenant_id=? AND revision=?", a.TenantID, st.revision).
			Where("EXISTS (SELECT 1 FROM tenant_members WHERE tenant_id=? AND user_id=? AND status=? AND deleted_at IS NULL AND role IN (?,?))",
				a.TenantID, a.UserID, types.TenantMemberStatusActive, types.TenantRoleAdmin, types.TenantRoleOwner).
			Updates(map[string]any{"revision": next, "policy_json": string(raw)})
		if q.Error != nil {
			return ErrUnavailable
		}
		if q.RowsAffected != 1 {
			return ErrConflict
		}
		ev := Event{ID: uuid.NewString(), TenantID: a.TenantID, ActorID: a.UserID,
			Action: "policy_update", Outcome: "allowed", Reason: "revision", PolicyRevision: next, OccurredAt: time.Now().UTC()}
		if tx.Create(&ev).Error != nil {
			return ErrUnavailable
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return next, nil
}

type AuditQuery struct {
	Limit  int
	KBID   string
	Action string
}

// QueryAudit is a limited own-tenant metadata view, not a CSV, system-wide
// search or a retention guarantee.
func (s *Service) QueryAudit(ctx context.Context, in AuditQuery) ([]Event, error) {
	a, st, e := s.administrator(ctx)
	if e != nil {
		return nil, e
	}
	if in.Limit <= 0 || in.Limit > 200 ||
		(in.KBID != "" && !validIdentifier(in.KBID)) ||
		(in.Action != "" && in.Action != "policy_update" && !validAction(Action(in.Action))) {
		return nil, ErrInvalid
	}
	if in.KBID != "" && !st.markers[in.KBID] {
		return nil, ErrDenied
	}
	now := time.Now().UTC()
	q := s.db.WithContext(ctx).Where("tenant_id=? AND occurred_at>=? AND occurred_at<=?", a.TenantID, now.Add(-7*24*time.Hour), now)
	if in.KBID != "" {
		q = q.Where("kb_id=?", in.KBID)
	}
	if in.Action != "" {
		q = q.Where("action=?", in.Action)
	}
	out := []Event{}
	if q.Order("occurred_at DESC,id DESC").Limit(in.Limit).Find(&out).Error != nil {
		return nil, ErrUnavailable
	}
	return out, nil
}
