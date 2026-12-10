package bankread

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/logger"
	"golang.org/x/time/rate"
	"gorm.io/gorm"
)

type policyAuthority struct{ policy *bankaccess.Service }

func (p policyAuthority) marked(ctx context.Context, scope Scope) (bool, error) {
	return p.policy.IsControlled(ctx, scope.TenantID, scope.LibraryID)
}

func (p policyAuthority) decide(ctx context.Context, scope Scope, active []activeVersion, action operation) ([]decision, error) {
	resources := make([]bankaccess.Resource, 0, len(active))
	for _, v := range active {
		resources = append(resources, bankaccess.Resource{
			TenantID: scope.TenantID, KBID: scope.LibraryID, DocID: v.DocumentID,
			Version: v.Revision, FolderID: v.FolderPath, FolderKnown: v.DocumentID != "", NativeAllowed: scope.NativeAllowed,
		})
	}
	op := bankaccess.Action(action)
	if scope.enrolled {
		ds, e := p.policy.DecideEnrolled(ctx, scope.LibraryID, resources, op)
		if e != nil {
			return nil, ErrUnavailable
		}
		result := make([]decision, len(ds))
		for i, d := range ds {
			if d.Allowed {
				result[i] = decision{Allowed: true, Policy: d.Revision, Receipt: d.Receipt}
			}
		}
		return result, nil
	}
	answers, err := p.policy.DecideMany(ctx, resources, op)
	if err != nil || len(answers) != len(resources) {
		return nil, ErrUnavailable
	}
	result := make([]decision, len(answers))
	for i, a := range answers {
		if a.Controlled && (a.Reason == "policy_unavailable" || a.Reason == "policy_missing") {
			return nil, ErrUnavailable
		}
		if a.Controlled && a.Revision > 0 && (a.Allowed || op == bankaccess.Catalog && deniedCatalogReason(a.Reason)) {
			result[i] = decision{Allowed: a.Allowed, Policy: a.Revision,
				Receipt: bankaccess.ReceiptItem{Resource: resources[i], Action: op, Decision: a}}
		}
	}
	return result, nil
}

func (p policyAuthority) release(ctx context.Context, ds []decision) error {
	items := make([]bankaccess.ReceiptItem, 0, len(ds))
	var enrolled []bankaccess.EnrolledReceipt
	for _, d := range ds {
		if x, ok := d.Receipt.(bankaccess.EnrolledReceipt); ok && d.Allowed {
			enrolled = append(enrolled, x)
			continue
		}
		witness, ok := d.Receipt.(bankaccess.ReceiptItem)
		if !ok || !d.Allowed || d.Policy != witness.Decision.Revision {
			return ErrUnavailable
		}
		items = append(items, witness)
	}
	if err := p.policy.ReceiptBatch(ctx, items); err != nil {
		return err
	}
	return p.policy.ReleaseEnrolled(ctx, enrolled)
}

func deniedCatalogReason(reason string) bool {
	switch reason {
	case "explicit_deny", "not_granted", "clearance":
		return true
	default:
		return false
	}
}

var denialAuditWarning = rate.NewLimiter(rate.Every(time.Minute), 1)

func (p policyAuthority) recordDenial(ctx context.Context, d decision) {
	item, ok := d.Receipt.(bankaccess.ReceiptItem)
	r, a := item.Resource, item.Decision
	if !ok || d.Allowed || a.Allowed || !a.Controlled || d.Policy <= 0 || d.Policy != a.Revision ||
		!deniedCatalogReason(a.Reason) || item.Action != bankaccess.Catalog || !r.NativeAllowed ||
		r.DocID != "" || r.Version != 0 || r.FolderKnown || r.FolderID != "" {
		return
	}
	// The sealed decision attests live native membership at evaluation. The
	// receipt writer rechecks the request seal. A sink failure stays a denial.
	if err := p.policy.ReceiptBatch(ctx, []bankaccess.ReceiptItem{item}); err != nil && denialAuditWarning.Allow() {
		logger.Warn(context.Background(), "controlled reader denial audit unavailable")
	}
}

type livePublication struct{ db *gorm.DB }

func published(v bankpublication.ActiveVersion) activeVersion {
	return activeVersion{DocumentID: v.NativeID, RecordID: v.RecordID, FolderPath: v.FolderPath, Revision: v.Version}
}

func (p livePublication) active(ctx context.Context, s Scope) (map[string]activeVersion, error) {
	rows, err := bankpublication.ActiveVersions(ctx, p.db, s.TenantID, s.LibraryID)
	if err != nil || rows == nil {
		return nil, ErrUnavailable
	}
	result := make(map[string]activeVersion, len(rows))
	for id, row := range rows {
		result[id] = published(row)
	}
	return result, nil
}
func (p livePublication) activeOne(ctx context.Context, s Scope, id string) (activeVersion, bool, error) {
	row, ok, err := bankpublication.ActiveVersionFor(ctx, p.db, s.TenantID, s.LibraryID, id)
	if errors.Is(err, bankpublication.ErrInvalid) {
		return activeVersion{}, false, nil
	}
	return published(row), ok, err
}

func liveReader(db *gorm.DB) Reader {
	return Reader{
		authority: policyAuthority{bankaccess.New(db)},
		store:     nativeStoreFor(db, livePublication{db: db}, bankpublication.NativeChannel),
	}
}
