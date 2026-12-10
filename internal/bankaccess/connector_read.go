package bankaccess

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Candidates is queried by a real synchronous web user; it is not a machine principal.
func (s *Service) ConnectorCandidates(ctx context.Context, kb string) ([]EnrolledScope, error) {
	a, ok := ActorFromContext(ctx)
	if !ok {
		return nil, ErrDenied
	}
	raw, e := s.EnrolledScopes(ctx, kb)
	if e != nil {
		return nil, e
	}
	db, e := s.connection(ctx)
	if e != nil {
		return nil, e
	}
	out := []EnrolledScope{}
	e = db.Transaction(func(tx *gorm.DB) error {
		for _, x := range raw {
			st, e := enrolledSnapshot(tx, subjectOf(a), x.KBID)
			if errors.Is(e, ErrDenied) {
				continue
			}
			if e != nil {
				return e
			}
			r := Resource{TenantID: x.Owner, KBID: x.KBID, NativeAllowed: true}
			if st.owner == x.Owner && st.allows(subjectOf(a), r, Catalog) && st.scopesAllow(subjectOf(a), r, Share, true) {
				out = append(out, x)
			}
		}
		return nil
	})
	return out, e
}

type PublishedApp struct{ id, digest, tool string }
type appSubject struct {
	user  readerSubject
	kb    string
	owner uint64
	state enrolledState
}

// The only authority carried into the reader is the authenticated application's credential.
// No user ID, scope, partition or native grant can be asserted by tool arguments.
func AuthenticatePublishedApp(ctx context.Context, tx *gorm.DB, id, digest, tool string) (PublishedApp, error) {
	p := PublishedApp{id, digest, tool}
	_, e := p.live(ctx, tx)
	return p, e
}
func (p PublishedApp) Matches(tool string) bool { return p.tool == tool && publishedTool(tool) }
func publishedTool(s string) bool {
	return s == "list_published_documents" || s == "search_published" || s == "read_published_excerpt"
}
func (p PublishedApp) live(ctx context.Context, tx *gorm.DB) (appSubject, error) {
	if len(p.id) != 36 || len(p.digest) != 64 || (p.tool != "" && !publishedTool(p.tool)) {
		return appSubject{}, ErrDenied
	}
	var row struct {
		TenantID            uint64
		UserID, KBID, Tools string
	}
	// Both the grant and its original reader assignment must still exist. Re-assigning the person
	// later cannot recreate the application binding removed on withdrawal.
	e := tx.WithContext(ctx).Table("bank_connector_grants a").Joins("JOIN bank_connector_reader_bindings b ON b.grant_id=a.id AND b.kb_id=a.kb_id AND b.user_id=a.user_id").
		Joins("JOIN tenants t ON t.id=a.tenant_id AND t.status='active' AND t.deleted_at IS NULL").
		Joins("JOIN bank_access_libraries mark ON mark.kb_id=b.kb_id JOIN tenants origin ON origin.id=mark.tenant_id AND origin.status='active' AND origin.deleted_at IS NULL").
		Where("a.id=? AND a.token_hash=? AND a.scope_kind='published' AND a.revoked_at IS NULL AND a.expires_at>?", p.id, p.digest, time.Now().UTC()).
		Select("a.tenant_id,a.user_id,a.kb_id,a.tools").Clauses(clause.Locking{Strength: "SHARE"}).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return appSubject{}, ErrDenied
	}
	if e != nil {
		return appSubject{}, ErrUnavailable
	}
	list := strings.Split(row.Tools, ",")
	for _, tool := range list {
		if !publishedTool(tool) {
			return appSubject{}, ErrDenied
		}
	}
	if p.tool != "" && !slices.Contains(list, p.tool) {
		return appSubject{}, ErrDenied
	}
	sub := readerSubject{row.UserID, row.TenantID}
	st, e := enrolledSnapshot(tx, sub, row.KBID)
	if e != nil {
		return appSubject{}, e
	}
	r := Resource{TenantID: st.owner, KBID: row.KBID, NativeAllowed: true}
	if !st.allows(sub, r, Catalog) || !st.scopesAllow(sub, r, Share, true) {
		return appSubject{}, ErrDenied
	}
	return appSubject{sub, row.KBID, st.owner, st}, nil
}
func (p PublishedApp) Coordinates(ctx context.Context, tx *gorm.DB) (uint64, string, error) {
	s, e := p.live(ctx, tx)
	return s.owner, s.kb, e
}

type PublishedAppDecision struct {
	Allow    bool
	Revision int64
	receipt  appAudit
}
type appAudit struct {
	id       string
	r        Resource
	op       Action
	revision int64
}

func (p PublishedApp) allowedAction(op Action) bool {
	if !publishedTool(p.tool) {
		return false
	}
	if op == Catalog || op == ReadDerived {
		return true
	}
	return p.tool == "search_published" && (op == Search || op == Cite)
}
func (p PublishedApp) Decide(ctx context.Context, tx *gorm.DB, rs []Resource, op Action) ([]PublishedAppDecision, error) {
	if !p.allowedAction(op) || len(rs) > 12000 {
		return nil, ErrDenied
	}
	s, e := p.live(ctx, tx)
	if e != nil {
		return nil, e
	}
	out := make([]PublishedAppDecision, len(rs))
	for i, r := range rs {
		if r.KBID != s.kb || r.TenantID != s.owner {
			return nil, ErrDenied
		}
		if s.state.allows(s.user, r, op) && s.state.scopesAllow(s.user, r, Share, true) {
			out[i] = PublishedAppDecision{true, s.state.rev, appAudit{p.id, r, op, s.state.rev}}
		}
	}
	return out, nil
}

// Release rechecks permission in the same transaction, using a machine audit identity
// linked to the employee by grant ID. Never writes a receipt impersonating the user.
func (p PublishedApp) Release(ctx context.Context, tx *gorm.DB, items []PublishedAppDecision) error {
	if len(items) > maxReceiptBatch {
		return ErrInvalid
	}
	s, e := p.live(ctx, tx)
	if e != nil {
		return e
	}
	rows := []Event{}
	for _, d := range items {
		x := d.receipt
		if !d.Allow || d.Revision != x.revision || x.id != p.id || x.revision != s.state.rev || !p.allowedAction(x.op) || x.r.KBID != s.kb || !s.state.allows(s.user, x.r, x.op) || !s.state.scopesAllow(s.user, x.r, Share, true) {
			return ErrDenied
		}
		rows = append(rows, Event{ID: uuid.NewString(), TenantID: s.owner, ActorID: "app:" + p.id, KBID: s.kb, DocID: x.r.DocID, Action: string(x.op), Outcome: "allowed", Reason: "published_app_read", PolicyRevision: x.revision, ResourceVersion: x.r.Version, OccurredAt: time.Now().UTC()})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.CreateInBatches(&rows, 40).Error
}
