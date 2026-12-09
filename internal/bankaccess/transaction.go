package bankaccess

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// accessEpoch locks the trusted policy and membership rows during a real
// transaction on PostgreSQL. SQLite serializes an actual writer and rejects
// an invalidated read snapshot. Unknown subjects never have a write epoch.
func accessEpoch(ctx context.Context, tx *gorm.DB, a Actor) (int64, error) {
	var policy policyRow
	e := tx.WithContext(ctx).Table("bank_access_policies").Select("revision").
		Where("tenant_id=?", a.TenantID).Clauses(clause.Locking{Strength: "SHARE"}).Take(&policy).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return 0, ErrDenied
	}
	if e != nil || policy.Revision <= 0 {
		return 0, ErrUnavailable
	}
	var row types.TenantMember
	e = tx.WithContext(ctx).Model(&types.TenantMember{}).Select("role").
		Where("tenant_id=? AND user_id=? AND status=?", a.TenantID, a.UserID, types.TenantMemberStatusActive).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return 0, ErrDenied
	}
	if e != nil {
		return 0, ErrUnavailable
	}
	if !row.Role.IsValid() {
		return 0, ErrDenied
	}
	return policy.Revision, nil
}

// DecideForWrite applies only to the authoritative transaction that is about
// to write Authors/Reviewers' protected content states. A caller aborts on
// any error or denied decision, and never substitutes the native role alone.
func (s *Service) DecideForWrite(ctx context.Context, tx *gorm.DB, r Resource, action Action) (Decision, error) {
	if _, e := s.connection(ctx); e != nil {
		return Decision{}, e
	}
	if tx == nil || tx.Statement == nil {
		return Decision{}, ErrUnavailable
	}
	if _, actual := tx.Statement.ConnPool.(gorm.TxCommitter); !actual {
		return Decision{}, ErrUnavailable
	}
	if action != Author && action != Review || !requestedResourceOK(r, action) {
		return Decision{}, ErrInvalid
	}
	person, ok := ActorFromContext(ctx)
	if !ok || !r.NativeAllowed || person.TenantID != r.TenantID {
		return Decision{}, ErrDenied
	}
	fresh := New(tx)
	epoch, e := accessEpoch(ctx, fresh.db, person)
	if e != nil {
		return Decision{}, e
	}
	d, e := fresh.Decide(ctx, r, action)
	if e != nil {
		return Decision{}, e
	}
	if !d.Controlled || !d.Allowed || d.Revision != epoch {
		return d, ErrDenied
	}
	return d, nil
}
