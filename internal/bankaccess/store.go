package bankaccess

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service {
	if db == nil || db.Config == nil {
		return &Service{}
	}
	if db.Logger != nil {
		// Do not interpolate policy/identity records into diagnostics.
		db = db.Session(&gorm.Session{Logger: db.Logger.LogMode(logger.Silent)})
	}
	return &Service{db: db}
}

func (s *Service) connection(ctx context.Context) (*gorm.DB, error) {
	if s == nil || s.db == nil || ctx == nil {
		return nil, ErrUnavailable
	}
	return s.db.WithContext(ctx), nil
}

func (s *Service) IsControlled(ctx context.Context, tenant uint64, kb string) (bool, error) {
	db, e := s.connection(ctx)
	if e != nil {
		return false, e
	}
	if tenant == 0 || !validIdentifier(kb) {
		return false, ErrInvalid
	}
	var n int64
	if db.Table("bank_access_libraries").Where("tenant_id=? AND kb_id=?", tenant, kb).Count(&n).Error != nil {
		return false, ErrUnavailable
	}
	return n == 1, nil
}

func (s *Service) HasAnyControlled(ctx context.Context) (bool, error) {
	db, e := s.connection(ctx)
	if e != nil {
		return false, e
	}
	var marker struct{ KBID string }
	e = db.Table("bank_access_libraries").Select("kb_id").Take(&marker).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if e != nil {
		return false, ErrUnavailable
	}
	return true, nil
}

type policyRow struct {
	Revision   int64
	PolicyJSON string
}

type policyState struct {
	markers  map[string]bool
	revision int64
	value    Policy
	valid    bool
}

func markerIDs(db *gorm.DB, tenant uint64) ([]string, error) {
	ids := []string{}
	if db.Table("bank_access_libraries").Where("tenant_id=?", tenant).Order("kb_id").
		Limit(MaxLibraries+1).Pluck("kb_id", &ids).Error != nil || len(ids) > MaxLibraries {
		return nil, ErrUnavailable
	}
	for _, id := range ids {
		if !validIdentifier(id) {
			return nil, ErrUnavailable
		}
	}
	return ids, nil
}

func (s *Service) ControlledLibraries(ctx context.Context, tenant uint64) ([]string, error) {
	db, e := s.connection(ctx)
	if e != nil {
		return nil, e
	}
	if tenant == 0 {
		return nil, ErrInvalid
	}
	return markerIDs(db, tenant)
}

func (s *Service) state(ctx context.Context, tenant uint64) (policyState, error) {
	st := policyState{markers: map[string]bool{}}
	q, e := s.connection(ctx)
	if e != nil {
		return st, e
	}
	if tenant == 0 {
		return st, ErrInvalid
	}
	e = q.Transaction(func(db *gorm.DB) error {
		ids, e := markerIDs(db, tenant)
		if e != nil {
			return e
		}
		for _, id := range ids {
			st.markers[id] = true
		}
		// The marker is only set in provisioning; edits never unmark. Only
		// the revision containing directory and rules is changed online.
		var saved policyRow
		e = db.Table("bank_access_policies").Select("revision", "policy_json").
			Where("tenant_id=?", tenant).Take(&saved).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil || saved.Revision <= 0 {
			return ErrUnavailable
		}
		st.revision = saved.Revision
		st.value, e = decodePolicy(saved.PolicyJSON)
		st.valid = e == nil
		return nil
	})
	if e != nil {
		return policyState{}, ErrUnavailable
	}
	return st, nil
}

// liveActor imposes current active native membership even if the deployment
// is using audit-only role checks, and never upgrades a native claim.
func (s *Service) liveActor(ctx context.Context, a Actor) (Actor, bool, error) {
	q, e := s.connection(ctx)
	if e != nil {
		return Actor{}, false, e
	}
	var roles []types.TenantRole
	e = q.Model(&types.TenantMember{}).Where("tenant_id=? AND user_id=? AND status=?",
		a.TenantID, a.UserID, types.TenantMemberStatusActive).Limit(2).Pluck("role", &roles).Error
	if e != nil {
		return Actor{}, false, ErrUnavailable
	}
	if len(roles) != 1 || !roles[0].IsValid() {
		return Actor{}, false, nil
	}
	if roles[0].Level() < a.Role.Level() {
		a.Role = roles[0]
	}
	return a, true, nil
}

type decisionProof struct {
	actor     Actor
	resource  Resource
	action    Action
	revision  int64
	allowed   bool
	reason    string
	seal      *admissionSeal
	expiresAt time.Time
}

func decideState(st policyState, a Actor, trusted bool, r Resource, action Action) Decision {
	return decideAt(st, a, trusted, r, action, time.Now().UTC())
}

func decideAt(st policyState, a Actor, trusted bool, r Resource, action Action, now time.Time) Decision {
	var expiry time.Time
	d := Decision{Controlled: st.markers[r.KBID], Reason: "native_denied"}
	switch {
	case !r.NativeAllowed:
	case !d.Controlled:
		d.Allowed, d.Reason = true, "ordinary"
	default:
		d.Revision = st.revision
		switch {
		case !trusted || a.TenantID != r.TenantID:
			d.Reason = "actor_denied"
		case !st.valid:
			d.Reason = "policy_unavailable"
		default:
			d.Reason, expiry = evaluateAt(st.value, a, r, action, now)
			d.Allowed = d.Reason == "allowed"
		}
	}
	if d.Controlled && trusted && a.TenantID == r.TenantID {
		d.proof = &decisionProof{actor: a, resource: r, action: action,
			revision: d.Revision, allowed: d.Allowed, reason: d.Reason, expiresAt: expiry}
	}
	return d
}

func (s *Service) Decide(ctx context.Context, r Resource, a Action) (Decision, error) {
	ds, e := s.DecideMany(ctx, []Resource{r}, a)
	if e != nil {
		return Decision{}, e
	}
	return ds[0], nil
}

// DecideMany uses one policy revision per tenant and preserves input order.
func (s *Service) DecideMany(ctx context.Context, resources []Resource, a Action) ([]Decision, error) {
	if ctx == nil || !validAction(a) || len(resources) > 12000 {
		return nil, ErrInvalid
	}
	result := make([]Decision, len(resources))
	loaded := make(map[uint64]policyState)
	raw, web := ActorFromContext(ctx)
	var current Actor
	var currentLoaded, usable bool
	now := time.Now().UTC()
	for i, r := range resources {
		if r.TenantID == 0 || !validIdentifier(r.KBID) {
			return nil, ErrInvalid
		}
		p, found := loaded[r.TenantID]
		if !found {
			var e error
			p, e = s.state(ctx, r.TenantID)
			if e != nil {
				return nil, e
			}
			loaded[r.TenantID] = p
		}
		if !currentLoaded && p.markers[r.KBID] && r.NativeAllowed && web && raw.TenantID == r.TenantID {
			var e error
			current, usable, e = s.liveActor(ctx, raw)
			if e != nil {
				return nil, e
			}
			currentLoaded = true
		}
		result[i] = decideAt(p, current, usable, r, a, now)
		if result[i].proof != nil {
			result[i].proof.seal = requestSeal(ctx)
		}
	}
	return result, nil
}

// DecideActions computes separable capabilities for a single verified scope,
// without combining roles computed on different policy revisions.
func (s *Service) DecideActions(ctx context.Context, r Resource, actions ...Action) (map[Action]Decision, error) {
	if ctx == nil || r.TenantID == 0 || !validIdentifier(r.KBID) || len(actions) == 0 || len(actions) > 10 {
		return nil, ErrInvalid
	}
	for _, a := range actions {
		if !validAction(a) {
			return nil, ErrInvalid
		}
	}
	st, e := s.state(ctx, r.TenantID)
	if e != nil {
		return nil, e
	}
	person, ok := ActorFromContext(ctx)
	if ok && st.markers[r.KBID] && r.NativeAllowed && person.TenantID == r.TenantID {
		person, ok, e = s.liveActor(ctx, person)
		if e != nil {
			return nil, e
		}
	}
	result := make(map[Action]Decision)
	now := time.Now().UTC()
	for _, a := range actions {
		d := decideAt(st, person, ok, r, a, now)
		if d.proof != nil {
			d.proof.seal = requestSeal(ctx)
		}
		result[a] = d
	}
	return result, nil
}
