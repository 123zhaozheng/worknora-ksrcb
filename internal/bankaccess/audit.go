package bankaccess

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxReceiptBatch = 200

type ReceiptItem struct {
	Resource Resource
	Action   Action
	Decision Decision
}

type Event struct {
	DirectoryTargetKind string    `json:"directory_target_kind,omitempty" gorm:"-"`
	DirectoryTargetID   string    `json:"directory_target_id,omitempty" gorm:"-"`
	DirectoryChange     string    `json:"directory_change,omitempty" gorm:"-"`
	ID                  string    `json:"trace_id"`
	TenantID            uint64    `json:"-"`
	ActorID             string    `json:"actor_id"`
	KBID                string    `json:"kb_id" gorm:"column:kb_id"`
	DocID               string    `json:"doc_id"`
	Action              string    `json:"action"`
	Outcome             string    `json:"outcome"`
	Reason              string    `json:"reason"`
	PolicyRevision      int64     `json:"policy_revision"`
	ResourceVersion     int64     `json:"resource_version"`
	OccurredAt          time.Time `json:"occurred_at"`
}

func (Event) TableName() string { return "bank_access_events" }

type receiptKey struct {
	resource Resource
	action   Action
}

// ReceiptBatch records the actual published resource/actions with no query,
// text, secret or attacker-provided reason. One actor, one request, one current
// revision, no partial success. Consumers fail closed before emitting data.
func (s *Service) ReceiptBatch(ctx context.Context, items []ReceiptItem) error {
	if len(items) == 0 {
		return nil
	}
	if len(items) > maxReceiptBatch {
		return ErrInvalid
	}
	actor, ok := ActorFromContext(ctx)
	seal := requestSeal(ctx)
	if !ok || seal == nil {
		return ErrDenied
	}
	q, err := s.connection(ctx)
	if err != nil {
		return err
	}
	var allowedRevision int64
	seen := make(map[receiptKey]decisionProof)
	records := make([]Event, 0, len(items))
	at := time.Now().UTC()
	for _, item := range items {
		r, a, d := item.Resource, item.Action, item.Decision
		p := d.proof
		if p == nil || p.seal != seal || !d.Controlled || actor.TenantID != p.actor.TenantID ||
			actor.UserID != p.actor.UserID || r != p.resource || a != p.action ||
			d.Revision != p.revision || d.Allowed != p.allowed || d.Reason != p.reason {
			return ErrDenied
		}
		if !requestedResourceOK(r, a) {
			return ErrInvalid
		}
		key := receiptKey{resource: r, action: a}
		if old, exists := seen[key]; exists {
			if old != *p {
				return ErrConflict
			}
			continue
		}
		seen[key] = *p
		outcome := "denied"
		if d.Allowed {
			if d.Revision <= 0 || allowedRevision > 0 && allowedRevision != d.Revision {
				return ErrConflict
			}
			allowedRevision, outcome = d.Revision, "allowed"
		}
		records = append(records, Event{ID: uuid.NewString(), TenantID: r.TenantID, ActorID: actor.UserID,
			KBID: r.KBID, DocID: r.DocID, Action: string(a), Outcome: outcome, Reason: p.reason,
			PolicyRevision: d.Revision, ResourceVersion: r.Version, OccurredAt: at})
	}

	expired := func(now time.Time) bool {
		for _, proof := range seen {
			if proof.allowed && !proof.expiresAt.IsZero() && !now.Before(proof.expiresAt) {
				return true
			}
		}
		return false
	}
	return q.Transaction(func(tx *gorm.DB) error {
		if allowedRevision > 0 {
			rev, e := accessEpoch(ctx, tx, actor)
			if errors.Is(e, ErrDenied) {
				return ErrConflict
			}
			if e != nil {
				return e
			}
			if rev != allowedRevision {
				return ErrConflict
			}
			current, live, e := New(tx).liveActor(ctx, actor)
			if e != nil {
				return e
			}
			if !live {
				return ErrConflict
			}
			seenKB := make(map[string]bool)
			kbs := make([]string, 0)
			for key, proof := range seen {
				if !proof.allowed {
					continue
				}
				if !current.Role.HasPermission(proof.actor.Role) {
					return ErrConflict
				}
				if !seenKB[key.resource.KBID] {
					seenKB[key.resource.KBID] = true
					kbs = append(kbs, key.resource.KBID)
				}
			}
			var n int64
			if tx.Table("bank_access_libraries").Where("tenant_id=? AND kb_id IN ?", actor.TenantID, kbs).Count(&n).Error != nil {
				return ErrUnavailable
			}
			if n != int64(len(kbs)) || expired(time.Now().UTC()) {
				return ErrConflict
			}
		}
		if tx.CreateInBatches(&records, 40).Error != nil {
			return ErrUnavailable
		}
		if expired(time.Now().UTC()) {
			return ErrConflict
		}
		return nil
	})
}

func (s *Service) Receipt(ctx context.Context, r Resource, a Action, d Decision) error {
	if !d.Controlled {
		return nil
	}
	return s.ReceiptBatch(ctx, []ReceiptItem{{Resource: r, Action: a, Decision: d}})
}
