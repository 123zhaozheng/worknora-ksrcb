package bankaccess

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BootstrapPlan contains no raw policy or other members. This entry point is
// intentionally never registered on an HTTP router; the installation operator
// must already have administrative database access and an approved change.
type BootstrapPlan struct {
	Revision int64
	Applied  bool
}

func (s *Service) BootstrapDirectory(ctx context.Context, tenant uint64, username string, apply bool, expect int64) (BootstrapPlan, error) {
	var out BootstrapPlan
	if tenant == 0 || !validDirectoryName(username) || apply && expect < 0 {
		return out, ErrInvalid
	}
	db, e := s.connection(ctx)
	if e != nil {
		return out, e
	}
	e = db.Transaction(func(tx *gorm.DB) error {
		var row policyRow
		e := tx.Table("bank_access_policies").Select("revision", "policy_json").Where("tenant_id=?", tenant).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
		newPolicy := errors.Is(e, gorm.ErrRecordNotFound)
		if e != nil && !newPolicy {
			return ErrUnavailable
		}
		if !newPolicy && (row.Revision <= 0 || row.Revision == math.MaxInt64) {
			return ErrUnavailable
		}
		out.Revision = row.Revision
		if apply && row.Revision != expect {
			return ErrConflict
		}
		var target struct{ UserID string }
		e = peopleQuery(tx, tenant).Select("tm.user_id AS user_id").Where("u.username=? AND u.is_active=? AND tm.status=? AND tm.role IN (?,?)", username, true, types.TenantMemberStatusActive, types.TenantRoleAdmin, types.TenantRoleOwner).
			Clauses(clause.Locking{Strength: "SHARE"}).Take(&target).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if e != nil {
			return ErrUnavailable
		}
		p := Policy{Members: map[string]Member{}, Libraries: map[string]LibraryPolicy{}}
		if newPolicy {
			// Never silently replace a damaged or missing policy for marked data.
			ids, err := markerIDs(tx, tenant)
			if err != nil {
				return ErrUnavailable
			}
			if len(ids) != 0 {
				return ErrConflict
			}
		} else {
			p, e = decodePolicy(row.PolicyJSON)
			if e != nil {
				return ErrUnavailable
			}
		}
		for _, m := range p.Members {
			if m.DirectoryAdmin {
				return ErrConflict
			}
		}
		m, ok := p.Members[target.UserID]
		if ok && !m.Active {
			return ErrDenied
		}
		if !ok {
			m = Member{Active: true, EmployeeID: uuid.NewString(), GeneratedSubject: true, Clearance: Public}
		}
		m.DirectoryAdmin = true
		p.Members[target.UserID] = m
		raw, e := json.Marshal(p)
		if e != nil || len(raw) > MaxPolicyBytes || !validPolicy(p) {
			return ErrInvalid
		}
		if !apply {
			return nil
		}
		next := row.Revision + 1
		if newPolicy {
			q := tx.Table("bank_access_policies").Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{"tenant_id": tenant, "revision": next, "policy_json": string(raw)})
			if q.Error != nil {
				return ErrUnavailable
			}
			if q.RowsAffected != 1 {
				return ErrConflict
			}
		} else {
			q := tx.Table("bank_access_policies").Where("tenant_id=? AND revision=?", tenant, expect).Updates(map[string]any{"revision": next, "policy_json": string(raw)})
			if q.Error != nil {
				return ErrUnavailable
			}
			if q.RowsAffected != 1 {
				return ErrConflict
			}
		}
		ev := Event{ID: uuid.NewString(), TenantID: tenant, ActorID: "trusted-directory-bootstrap", Action: "directory_bootstrap", Outcome: "allowed", Reason: "offline_operator", PolicyRevision: next, OccurredAt: time.Now().UTC()}
		trace := directoryTrace{EventID: ev.ID, TenantID: tenant, TargetKind: "employee", TargetID: target.UserID, ChangeKind: "bootstrap"}
		if tx.Create(&ev).Error != nil || tx.Create(&trace).Error != nil {
			return ErrUnavailable
		}
		out.Applied = true
		out.Revision = next
		return nil
	})
	if e != nil {
		return BootstrapPlan{}, e
	}
	return out, nil
}
